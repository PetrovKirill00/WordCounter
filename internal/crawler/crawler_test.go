package crawler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"google.golang.org/grpc"
)

// fakeGRPCClient имитирует центральный сервер без сетевого соединения.
// Мы заранее задаём его ответы и сохраняем все полученные запросы.
type fakeGRPCClient struct {
	acquireResponse *pb.AcquireURLResponse
	acquireErr      error
	submitErr       error

	acquireRequests []*pb.AcquireURLRequest
	submitRequests  []*pb.SubmitResultRequest
}

func (f *fakeGRPCClient) AcquireURL(
	ctx context.Context,
	req *pb.AcquireURLRequest,
	opts ...grpc.CallOption,
) (*pb.AcquireURLResponse, error) {
	f.acquireRequests = append(f.acquireRequests, req)
	return f.acquireResponse, f.acquireErr
}

func (f *fakeGRPCClient) SubmitResult(
	ctx context.Context,
	req *pb.SubmitResultRequest,
	opts ...grpc.CallOption,
) (*pb.SubmitResultResponse, error) {
	f.submitRequests = append(f.submitRequests, req)
	if f.submitErr != nil {
		return nil, f.submitErr
	}
	return &pb.SubmitResultResponse{}, nil
}

// Метод необходим для реализации WordCountServiceClient,
// но processURL не должен его вызывать.
func (f *fakeGRPCClient) RenewLease(
	ctx context.Context,
	req *pb.RenewLeaseRequest,
	opts ...grpc.CallOption,
) (*pb.RenewLeaseResponse, error) {
	panic("unexpected RenewLease call")
}

// Проверяем соответствие fakeGRPCClient интерфейсу при компиляции.
var _ pb.WordCountServiceClient = (*fakeGRPCClient)(nil)

type allowAllRobots struct{}

func (allowAllRobots) Allowed(
	ctx context.Context,
	rawURL string,
) (bool, error) {
	return true, nil
}

var _ RobotsChecker = allowAllRobots{}

func TestProcessURLSuccess(t *testing.T) {
	// Запускаем временный HTTP-сервер.
	var httpCalls atomic.Int32
	httpServer := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			httpCalls.Add(1)
			if r.Method != http.MethodGet || r.URL.Path != "/page" {
				t.Errorf("unexpected HTTP request: %s %s", r.Method, r.URL.Path)
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `
				<html>
					<head><title>Ignored title</title></head>
					<body>
						<p>Hello hello world</p>
						<a href="/next#top">world</a>
						<script>ignored script</script>
					</body>
				</html>
			`)
		},
	))
	defer httpServer.Close()

	rawURL := httpServer.URL + "/page"
	client := &fakeGRPCClient{
		acquireResponse: &pb.AcquireURLResponse{
			Status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			LeaseId: "test-lease",
		},
	}
	c := New(
		Config{CrawlerID: "test-crawler"},
		client,
		httpServer.Client(),
		nil,
		allowAllRobots{},
	)

	// Выполняем настоящую обработку страницы.
	links, err := c.processURL(context.Background(), rawURL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Проверяем найденные и нормализованные ссылки.
	wantLinks := []string{httpServer.URL + "/next"}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Errorf("links = %v, want %v", links, wantLinks)
	}
	if got := httpCalls.Load(); got != 1 {
		t.Errorf("HTTP calls = %d, want 1", got)
	}

	// Проверяем запрос получения аренды.
	if len(client.acquireRequests) != 1 {
		t.Fatalf("AcquireURL calls = %d, want 1", len(client.acquireRequests))
	}
	acquire := client.acquireRequests[0]
	if acquire.GetCrawlerId() != "test-crawler" || acquire.GetUrl() != rawURL {
		t.Errorf("unexpected AcquireURL request: %v", acquire)
	}

	// Проверяем запрос отправки результата.
	if len(client.submitRequests) != 1 {
		t.Fatalf("SubmitResult calls = %d, want 1", len(client.submitRequests))
	}
	submit := client.submitRequests[0]
	if submit.GetCrawlerId() != "test-crawler" ||
		submit.GetUrl() != rawURL ||
		submit.GetLeaseId() != "test-lease" {
		t.Errorf("unexpected SubmitResult request: %v", submit)
	}

	// Считается также видимый текст внутри <a>, но не title и script.
	wantCounts := map[string]int64{"hello": 2, "world": 2}
	if !reflect.DeepEqual(submit.GetWordCounts(), wantCounts) {
		t.Errorf("word counts = %v, want %v", submit.GetWordCounts(), wantCounts)
	}
}

func TestProcessURLRedirect(t *testing.T) {
	// Исходный и фактический URL находятся в разных каталогах.
	httpServer := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/start":
				http.Redirect(w, r, "/articles/index.html", http.StatusFound)
			case "/articles/index.html":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<html><body><a href="next.html">Next</a></body></html>`)
			default:
				t.Errorf("unexpected HTTP path: %s", r.URL.Path)
				http.NotFound(w, r)
			}
		},
	))
	defer httpServer.Close()

	rawURL := httpServer.URL + "/start"
	client := &fakeGRPCClient{
		acquireResponse: &pb.AcquireURLResponse{
			Status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			LeaseId: "test-lease",
		},
	}
	c := New(
		Config{CrawlerID: "test-crawler"},
		client,
		httpServer.Client(),
		nil,
		allowAllRobots{},
	)

	links, err := c.processURL(context.Background(), rawURL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Относительная ссылка разрешается относительно фактического URL.
	wantLinks := []string{httpServer.URL + "/articles/next.html"}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Errorf("links = %v, want %v", links, wantLinks)
	}

	// Но аренда и результат относятся к исходному URL.
	if len(client.acquireRequests) != 1 || len(client.submitRequests) != 1 {
		t.Fatalf("AcquireURL calls = %d, SubmitResult calls = %d, want 1 each",
			len(client.acquireRequests), len(client.submitRequests))
	}
	if got := client.acquireRequests[0].GetUrl(); got != rawURL {
		t.Errorf("acquire URL = %q, want %q", got, rawURL)
	}
	if got := client.submitRequests[0].GetUrl(); got != rawURL {
		t.Errorf("submit URL = %q, want %q", got, rawURL)
	}
}

// Проверяем ранние выходы и ошибки на разных этапах обработки.
func TestProcessURLFailures(t *testing.T) {
	acquireErr := errors.New("acquire failed")
	submitErr := errors.New("submit failed")

	tests := []struct {
		name            string
		status          pb.AcquireURLStatus
		leaseID         string
		acquireErr      error
		submitErr       error
		httpStatus      int
		contentType     string
		wantErr         string
		wantCause       error
		wantHTTPCalls   int32
		wantSubmitCalls int
	}{
		{
			name:   "busy",
			status: pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY,
		},
		{
			name:   "completed",
			status: pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED,
		},
		{
			name:    "unspecified status",
			status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_UNSPECIFIED,
			wantErr: "unknown acquire status",
		},
		{
			name:    "unknown status",
			status:  pb.AcquireURLStatus(999),
			wantErr: "unknown acquire status",
		},
		{
			name:    "empty lease ID",
			status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			wantErr: "server returned empty lease ID",
		},
		{
			name:       "acquire error",
			acquireErr: acquireErr,
			wantErr:    "acquire URL after 1 attempt(s):",
			wantCause:  acquireErr,
		},
		{
			name:          "fetch error",
			status:        pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			leaseID:       "test-lease",
			httpStatus:    http.StatusNotFound,
			wantErr:       "fetch URL: unexpected HTTP status: 404",
			wantHTTPCalls: 1,
		},
		{
			name:          "unsupported content type",
			status:        pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			leaseID:       "test-lease",
			contentType:   "application/pdf",
			wantErr:       "fetch URL: unsupported Content-Type",
			wantHTTPCalls: 1,
		},
		{
			name:            "submit error",
			status:          pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			leaseID:         "test-lease",
			submitErr:       submitErr,
			wantErr:         "submit result after 1 attempt(s):",
			wantCause:       submitErr,
			wantHTTPCalls:   1,
			wantSubmitCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// HTTP-обработчик работает в отдельной goroutine.
			// atomic позволяет безопасно считать запросы.
			var httpCalls atomic.Int32
			httpServer := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					httpCalls.Add(1)
					if tt.httpStatus != 0 {
						w.WriteHeader(tt.httpStatus)
						return
					}
					contentType := tt.contentType
					if contentType == "" {
						contentType = "text/html; charset=utf-8"
					}
					w.Header().Set("Content-Type", contentType)
					fmt.Fprint(w, `<html><body><a href="/next">Next</a></body></html>`)
				},
			))
			defer httpServer.Close()

			client := &fakeGRPCClient{
				acquireResponse: &pb.AcquireURLResponse{
					Status:  tt.status,
					LeaseId: tt.leaseID,
				},
				acquireErr: tt.acquireErr,
				submitErr:  tt.submitErr,
			}
			if tt.acquireErr != nil {
				client.acquireResponse = nil
			}
			c := New(
				Config{CrawlerID: "test-crawler"},
				client,
				httpServer.Client(),
				nil,
				allowAllRobots{},
			)
			rawURL := httpServer.URL + "/page"

			links, err := c.processURL(context.Background(), rawURL)

			// Проверяем наличие или отсутствие ожидаемой ошибки.
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want error containing %q", err, tt.wantErr)
			}
			// Проверяем, что исходная ошибка не теряется при обёртывании через %w.
			if tt.wantCause != nil && !errors.Is(err, tt.wantCause) {
				t.Errorf("error = %v, want wrapped cause %v", err, tt.wantCause)
			}
			if links != nil {
				t.Errorf("links = %v, want nil", links)
			}

			// AcquireURL вызывается всегда и ровно один раз.
			if len(client.acquireRequests) != 1 {
				t.Errorf("AcquireURL calls = %d, want 1", len(client.acquireRequests))
			}
			if got := httpCalls.Load(); got != tt.wantHTTPCalls {
				t.Errorf("HTTP calls = %d, want %d", got, tt.wantHTTPCalls)
			}
			if got := len(client.submitRequests); got != tt.wantSubmitCalls {
				t.Errorf("SubmitResult calls = %d, want %d", got, tt.wantSubmitCalls)
			}
		})
	}
}
