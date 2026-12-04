package crawler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
)

// Адаптер: любую функцию с нужной сигнатурой можно использовать
// как SeedProvider. Настоящая Википедия в тестах Run не нужна.
type runTestSeedFunc func(context.Context) (string, error)

func (f runTestSeedFunc) NextSeed(ctx context.Context) (string, error) {
	return f(ctx)
}

// Адаптер для подмены HTTP-транспорта без запуска HTTP-сервера.
type runTestTransportFunc func(*http.Request) (*http.Response, error)

func (f runTestTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

var _ SeedProvider = runTestSeedFunc(nil)
var _ http.RoundTripper = runTestTransportFunc(nil)

const runTestBaseURL = "https://example.test"

// Создаём crawler с корректной конфигурацией и fakeGRPCClient
// из crawler_test.go. Не зависим от порядка аргументов New().
// По умолчанию любые обращения к HTTP или SeedProvider запрещены.
func newRunTestCrawler(t *testing.T) (*Crawler, *fakeGRPCClient) {
	t.Helper()
	client := &fakeGRPCClient{
		acquireResponse: &pb.AcquireURLResponse{
			Status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			LeaseId: "test-lease",
		},
	}
	c := &Crawler{
		config: Config{
			CrawlerID:        "test-crawler",
			MaxFrontier:      100,
			MaxURLsPerOrigin: defaultMaxURLsPerOrigin,
			MaxSeen:          100,
		},
		frontier:   newFrontier(100, defaultMaxURLsPerOrigin),
		seen:       make(map[string]struct{}),
		grpcClient: client,
		httpClient: &http.Client{Transport: runTestTransportFunc(
			func(req *http.Request) (*http.Response, error) {
				t.Fatalf("unexpected HTTP request: %s", req.URL)
				return nil, errors.New("unexpected HTTP request")
			},
		)},
		seedProvider: runTestSeedFunc(func(ctx context.Context) (string, error) {
			t.Fatal("unexpected NextSeed call")
			return "", errors.New("unexpected NextSeed call")
		}),
		robots: allowAllRobots{},
	}
	return c, client
}

// Последовательно возвращаем заданные URL (или ошибки).
// Когда ответы закончились, отменяем родительский контекст,
// чтобы Run завершился без ожидания таймаута.
type runTestSeedReply struct {
	url string
	err error
}

func setRunTestSeeds(c *Crawler, cancel context.CancelFunc, replies ...runTestSeedReply) *int {
	calls := 0
	c.seedProvider = runTestSeedFunc(func(ctx context.Context) (string, error) {
		i := calls
		calls++
		if i >= len(replies) {
			cancel()
			return "", ctx.Err()
		}
		return replies[i].url, replies[i].err
	})
	return &calls
}

// Описываем страницы графа: путь -> HTML и HTTP-статус.
// Нулевой статус означает HTTP 200. Запоминаем порядок запросов.
type runTestPage struct {
	body   string
	status int
}

func setRunTestPages(t *testing.T, c *Crawler, pages map[string]runTestPage) *[]string {
	t.Helper()
	var requests []string
	c.httpClient = &http.Client{Transport: runTestTransportFunc(
		func(req *http.Request) (*http.Response, error) {
			requests = append(requests, req.URL.String())
			if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "example.test" {
				t.Fatalf("unexpected HTTP request: %s %s", req.Method, req.URL)
			}
			page, ok := pages[req.URL.Path]
			if !ok {
				t.Fatalf("unexpected HTTP path: %s", req.URL.Path)
			}
			status := page.status
			if status == 0 {
				status = http.StatusOK
			}
			return &http.Response{
				StatusCode: status,
				Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
				Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader(page.body)),
				Request:    req, // fetchURL читает фактический URL из resp.Request.
			}, nil
		},
	)}
	return &requests
}

func runTestURLs(paths ...string) []string {
	urls := make([]string, 0, len(paths))
	for _, path := range paths {
		urls = append(urls, runTestBaseURL+path)
	}
	return urls
}

func assertRunTestURLs(t *testing.T, client *fakeGRPCClient, httpRequests []string, wantAcquire, wantHTTP, wantSubmit []string) {
	t.Helper()
	acquired := make([]string, 0, len(client.acquireRequests))
	for _, req := range client.acquireRequests {
		acquired = append(acquired, req.GetUrl())
		if req.GetCrawlerId() != "test-crawler" {
			t.Errorf("unexpected crawler ID in AcquireURL: %q", req.GetCrawlerId())
		}
	}
	submitted := make([]string, 0, len(client.submitRequests))
	for _, req := range client.submitRequests {
		submitted = append(submitted, req.GetUrl())
		if req.GetCrawlerId() != "test-crawler" || req.GetLeaseId() != "test-lease" {
			t.Errorf("unexpected SubmitResult request: %v", req)
		}
	}
	// Сравниваем последовательности, считая nil и пустой срез равными.
	for _, check := range []struct {
		name string
		got  []string
		want []string
	}{
		{"AcquireURL", acquired, wantAcquire},
		{"HTTP", httpRequests, wantHTTP},
		{"SubmitResult", submitted, wantSubmit},
	} {
		if !slices.Equal(check.got, check.want) {
			t.Errorf("%s URLs = %v, want %v", check.name, check.got, check.want)
		}
	}
}

// Run бесконечен, поэтому задаём страховочный таймаут каждому
// сценарию. DeadlineExceeded вместо Canceled означает провал теста.
func assertRunTestCanceled(t *testing.T, c *Crawler, ctx context.Context) {
	t.Helper()
	if err := c.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
}

func TestRunInvalidConfig(t *testing.T) {
	tests := []struct {
		name    string
		change  func(*Crawler)
		wantErr string
	}{
		{"empty crawler ID", func(c *Crawler) { c.config.CrawlerID = "" }, "crawler ID is empty"},
		{"zero MaxFrontier", func(c *Crawler) { c.config.MaxFrontier = 0 }, "MaxFrontier must be positive"},
		{"negative MaxFrontier", func(c *Crawler) { c.config.MaxFrontier = -1 }, "MaxFrontier must be positive"},
		{"negative MaxURLsPerOrigin", func(c *Crawler) { c.config.MaxURLsPerOrigin = -1 }, "MaxURLsPerOrigin must be positive"},
		{"zero MaxSeen", func(c *Crawler) { c.config.MaxSeen = 0 }, "MaxSeen must be positive"},
		{"negative MaxSeen", func(c *Crawler) { c.config.MaxSeen = -1 }, "MaxSeen must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, client := newRunTestCrawler(t)
			tt.change(c)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			err := c.Run(ctx)
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("Run error = %v, want %q", err, tt.wantErr)
			}
			assertRunTestURLs(t, client, nil, nil, nil, nil)
		})
	}
}

func TestRunNilDependencies(t *testing.T) {
	tests := []struct {
		name    string
		change  func(*Crawler)
		wantErr string
	}{
		{"nil gRPC client", func(c *Crawler) { c.grpcClient = nil }, "gRPC client is nil"},
		{"nil HTTP client", func(c *Crawler) { c.httpClient = nil }, "HTTP client is nil"},
		{"nil seed provider", func(c *Crawler) { c.seedProvider = nil }, "seed provider is nil"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, client := newRunTestCrawler(t)
			tt.change(c)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			err := c.Run(ctx)
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("Run error = %v, want %q", err, tt.wantErr)
			}
			assertRunTestURLs(t, client, nil, nil, nil, nil)
		})
	}
}

func TestRunCanceledContext(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Даже при непустом frontier Run не должен начинать обработку.
	c.enqueue(runTestBaseURL + "/a")
	assertRunTestCanceled(t, c, ctx)
	assertRunTestURLs(t, client, nil, nil, nil, nil)
	if c.frontier.Len() != 1 {
		t.Errorf("frontier size = %d, want 1", c.frontier.Len())
	}
}

func TestRunTraversal(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// A -> B, C; C -> D, A; D -> B; B -> A.
	// FIFO внутри одного origin даёт A, B, C, D. Циклы и повторные ссылки не обходятся дважды.
	calls := setRunTestSeeds(c, cancel, runTestSeedReply{url: runTestBaseURL + "/a"})
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/a": {body: `<html><body><a href="/b">B</a><a href="/c">C</a><a href="/c#top">C</a></body></html>`},
		"/b": {body: `<html><body><a href="/a">A</a></body></html>`},
		"/c": {body: `<html><body><a href="/d">D</a><a href="/a">A</a></body></html>`},
		"/d": {body: `<html><body><a href="/b">B</a></body></html>`},
	})

	assertRunTestCanceled(t, c, ctx)
	want := runTestURLs("/a", "/b", "/c", "/d")
	assertRunTestURLs(t, client, *requests, want, want, want)
	if *calls != 2 {
		t.Errorf("NextSeed calls = %d, want 2", *calls)
	}
	if c.frontier.Len() != 0 || len(c.seen) != 4 {
		t.Errorf("frontier size = %d, seen size = %d; want 0 and 4", c.frontier.Len(), len(c.seen))
	}
	if len(client.submitRequests) > 0 {
		wantCounts := map[string]int64{"b": 1, "c": 2}
		if got := client.submitRequests[0].GetWordCounts(); !reflect.DeepEqual(got, wantCounts) {
			t.Errorf("word counts = %v, want %v", got, wantCounts)
		}
	}
}

func TestRunSeedRefill(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	calls := setRunTestSeeds(c, cancel,
		runTestSeedReply{url: runTestBaseURL + "/first"},
		runTestSeedReply{url: runTestBaseURL + "/second"},
	)
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/first":  {body: `<html><body>First</body></html>`},
		"/second": {body: `<html><body>Second</body></html>`},
	})
	assertRunTestCanceled(t, c, ctx)
	want := runTestURLs("/first", "/second")
	assertRunTestURLs(t, client, *requests, want, want, want)
	if *calls != 3 {
		t.Errorf("NextSeed calls = %d, want 3", *calls)
	}
}

func TestRunProcessError(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	calls := setRunTestSeeds(c, cancel, runTestSeedReply{url: runTestBaseURL + "/start"})
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/start": {body: `<html><body><a href="/bad">Bad</a><a href="/good">Good</a></body></html>`},
		"/bad":   {status: http.StatusNotFound},
		"/good":  {body: `<html><body>Good</body></html>`},
	})
	assertRunTestCanceled(t, c, ctx)
	want := runTestURLs("/start", "/bad", "/good")
	// После 404 crawler обязан обработать /good, не отправляя результат /bad.
	assertRunTestURLs(t, client, *requests, want, want, runTestURLs("/start", "/good"))
	if *calls != 2 {
		t.Errorf("NextSeed calls = %d, want 2", *calls)
	}
}

func TestRunSeedError(t *testing.T) {
	c, client := newRunTestCrawler(t)
	// Run ждёт 5 секунд после ошибки NextSeed, поэтому даём запас.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	calls := setRunTestSeeds(c, cancel,
		runTestSeedReply{err: errors.New("temporary seed error")},
		runTestSeedReply{url: runTestBaseURL + "/a"},
	)
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/a": {body: `<html><body>Success</body></html>`},
	})
	assertRunTestCanceled(t, c, ctx)
	want := runTestURLs("/a")
	assertRunTestURLs(t, client, *requests, want, want, want)
	if *calls != 3 {
		t.Errorf("NextSeed calls = %d, want 3", *calls)
	}
}

func TestRunDuplicateSeed(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	calls := setRunTestSeeds(c, cancel,
		runTestSeedReply{url: runTestBaseURL + "/a"},
		runTestSeedReply{url: runTestBaseURL + "/a"}, // Повторный seed.
		runTestSeedReply{url: runTestBaseURL + "/b"},
	)
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/a": {body: `<html><body>A</body></html>`},
		"/b": {body: `<html><body>B</body></html>`},
	})
	assertRunTestCanceled(t, c, ctx)
	want := runTestURLs("/a", "/b")
	assertRunTestURLs(t, client, *requests, want, want, want)
	if *calls != 4 {
		t.Errorf("NextSeed calls = %d, want 4", *calls)
	}
}

func TestRunSkippedURLs(t *testing.T) {
	for _, status := range []pb.AcquireURLStatus{
		pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY,
		pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED,
	} {
		t.Run(status.String(), func(t *testing.T) {
			c, client := newRunTestCrawler(t)
			client.acquireResponse.Status = status
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			calls := setRunTestSeeds(c, cancel,
				runTestSeedReply{url: runTestBaseURL + "/a"},
				runTestSeedReply{url: runTestBaseURL + "/b"},
			)
			assertRunTestCanceled(t, c, ctx)
			// Для BUSY/COMPLETED не скачиваем страницы и не отправляем результат.
			assertRunTestURLs(t, client, nil, runTestURLs("/a", "/b"), nil, nil)
			if *calls != 3 {
				t.Errorf("NextSeed calls = %d, want 3", *calls)
			}
		})
	}
}

func TestRunCancelDuringFetch(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c.enqueue(runTestBaseURL + "/a")
	// Отменяем родительский контекст во время HTTP-запроса.
	c.httpClient = &http.Client{Transport: runTestTransportFunc(
		func(req *http.Request) (*http.Response, error) {
			cancel()
			return nil, req.Context().Err()
		},
	)}
	assertRunTestCanceled(t, c, ctx)
	if len(client.acquireRequests) != 1 || len(client.submitRequests) != 0 {
		t.Errorf("AcquireURL calls = %d, SubmitResult calls = %d; want 1 and 0", len(client.acquireRequests), len(client.submitRequests))
	}
}

func TestRunCanceledDuplicateWait(t *testing.T) {
	c, client := newRunTestCrawler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	seed := runTestBaseURL + "/a"
	// Имитируем ранее обнаруженный URL, которого уже нет во frontier.
	c.seen[seed] = struct{}{}
	calls := 0
	c.seedProvider = runTestSeedFunc(func(context.Context) (string, error) {
		calls++
		cancel()
		return seed, nil
	})
	// После enqueue очередь останется пустой, а select получит ctx.Done().
	assertRunTestCanceled(t, c, ctx)
	assertRunTestURLs(t, client, nil, nil, nil, nil)
	if calls != 1 {
		t.Errorf("NextSeed calls = %d, want 1", calls)
	}
}
