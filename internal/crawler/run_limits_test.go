package crawler

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
)

// Проверяем остановку на заданном числе попыток и сохранение frontier.
func TestRunMaxPages(t *testing.T) {
	for _, tt := range []struct {
		name         string
		limit        int
		wantPaths    []string
		wantFrontier []string
	}{
		{"one page", 1, []string{"/a"}, []string{"/b"}},
		{"two pages", 2, []string{"/a", "/b"}, []string{"/c"}},
		{"empty frontier at limit", 3, []string{"/a", "/b", "/c"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, client := newRunTestCrawler(t)
			c.config.MaxPages = tt.limit
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			calls := setRunTestSeeds(c, cancel, runTestSeedReply{url: runTestBaseURL + "/a"})
			requests := setRunTestPages(t, c, map[string]runTestPage{
				"/a": {body: `<html><body><a href="/b">B</a></body></html>`},
				"/b": {body: `<html><body><a href="/c">C</a></body></html>`},
				"/c": {body: `<html><body>C</body></html>`},
			})

			if err := c.Run(ctx); err != nil {
				t.Fatalf("Run error = %v, want nil", err)
			}
			want := runTestURLs(tt.wantPaths...)
			assertRunTestURLs(t, client, *requests, want, want, want)
			if *calls != 1 {
				t.Errorf("NextSeed calls = %d, want 1", *calls)
			}
			if want := runTestURLs(tt.wantFrontier...); !slices.Equal(c.frontier.queues[runTestBaseURL], want) {
				t.Errorf("frontier = %v, want %v", c.frontier, want)
			}
		})
	}
}

// Ошибка скачивания тоже расходует лимит попыток.
func TestRunMaxPagesCountsFetchFailure(t *testing.T) {
	c, client := newRunTestCrawler(t)
	c.config.MaxPages = 2
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	calls := setRunTestSeeds(c, cancel, runTestSeedReply{url: runTestBaseURL + "/a"})
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/a":    {body: `<html><body><a href="/bad">Bad</a><a href="/good">Good</a></body></html>`},
		"/bad":  {status: http.StatusNotFound},
		"/good": {body: `<html><body>Good</body></html>`},
	})

	if err := c.Run(ctx); err != nil {
		t.Fatalf("Run error = %v, want nil", err)
	}
	want := runTestURLs("/a", "/bad")
	assertRunTestURLs(t, client, *requests, want, want, runTestURLs("/a"))
	if *calls != 1 {
		t.Errorf("NextSeed calls = %d, want 1", *calls)
	}
	if want := runTestURLs("/good"); !slices.Equal(c.frontier.queues[runTestBaseURL], want) {
		t.Errorf("frontier = %v, want %v", c.frontier, want)
	}
}

// BUSY и COMPLETED тоже считаются попытками, хотя HTTP-запросов нет.
func TestRunMaxPagesCountsAcquireSkip(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status pb.AcquireURLStatus
	}{
		{"busy", pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY},
		{"completed", pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, client := newRunTestCrawler(t)
			c.config.MaxPages = 1
			client.acquireResponse = &pb.AcquireURLResponse{Status: tt.status}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			// FIFO: сначала /first. Второй URL должен остаться в frontier.
			c.enqueue(runTestBaseURL + "/first")
			c.enqueue(runTestBaseURL + "/second")

			if err := c.Run(ctx); err != nil {
				t.Fatalf("Run error = %v, want nil", err)
			}
			assertRunTestURLs(t, client, nil, runTestURLs("/first"), nil, nil)
			if want := runTestURLs("/second"); !slices.Equal(c.frontier.queues[runTestBaseURL], want) {
				t.Errorf("frontier = %v, want %v", c.frontier, want)
			}
		})
	}
}

type maxPagesTestRobots struct {
	checked []string
}

func (r *maxPagesTestRobots) Allowed(_ context.Context, rawURL string) (bool, error) {
	r.checked = append(r.checked, rawURL)
	return false, nil
}

// Запрещённая robots.txt страница расходует лимит даже до AcquireURL.
func TestRunMaxPagesCountsRobotsDenied(t *testing.T) {
	c, client := newRunTestCrawler(t)
	c.config.MaxPages = 1
	robots := &maxPagesTestRobots{}
	c.robots = robots
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	c.enqueue(runTestBaseURL + "/first")
	c.enqueue(runTestBaseURL + "/second")

	if err := c.Run(ctx); err != nil {
		t.Fatalf("Run error = %v, want nil", err)
	}
	assertRunTestURLs(t, client, nil, nil, nil, nil)
	if want := runTestURLs("/first"); !slices.Equal(robots.checked, want) {
		t.Errorf("robots checked = %v, want %v", robots.checked, want)
	}
	if want := runTestURLs("/second"); !slices.Equal(c.frontier.queues[runTestBaseURL], want) {
		t.Errorf("frontier = %v, want %v", c.frontier, want)
	}
}

// Ноль означает отсутствие лимита. Run прекращается по отмене контекста.
func TestRunMaxPagesUnlimited(t *testing.T) {
	c, client := newRunTestCrawler(t)
	c.config.MaxPages = 0
	ctx, deadlineCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer deadlineCancel()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	calls := setRunTestSeeds(c, cancel,
		runTestSeedReply{url: runTestBaseURL + "/a"},
		runTestSeedReply{url: runTestBaseURL + "/b"},
	)
	requests := setRunTestPages(t, c, map[string]runTestPage{
		"/a": {body: `<html><body>A</body></html>`},
		"/b": {body: `<html><body>B</body></html>`},
	})

	assertRunTestCanceled(t, c, ctx)
	want := runTestURLs("/a", "/b")
	assertRunTestURLs(t, client, *requests, want, want, want)
	if *calls != 3 {
		t.Errorf("NextSeed calls = %d, want 3", *calls)
	}
}

// Отрицательный лимит считается ошибкой конфигурации.
func TestRunMaxPagesNegative(t *testing.T) {
	c, client := newRunTestCrawler(t)
	c.config.MaxPages = -1
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err := c.Run(ctx)
	if err == nil || err.Error() != "MaxPages must not be negative" {
		t.Fatalf("Run error = %v, want MaxPages must not be negative", err)
	}
	assertRunTestURLs(t, client, nil, nil, nil, nil)
}
