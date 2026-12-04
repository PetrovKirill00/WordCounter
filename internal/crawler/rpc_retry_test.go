package crawler

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Переиспользуем существующий fakeGRPCClient, но разрешаем
// задавать поведение AcquireURL отдельно для каждой попытки.
type retryTestClient struct {
	*fakeGRPCClient
	acquire func(context.Context, int) (*pb.AcquireURLResponse, error)
}

func (f *retryTestClient) AcquireURL(ctx context.Context, req *pb.AcquireURLRequest, _ ...grpc.CallOption) (*pb.AcquireURLResponse, error) {
	f.acquireRequests = append(f.acquireRequests, req)
	return f.acquire(ctx, len(f.acquireRequests))
}

var _ pb.WordCountServiceClient = (*retryTestClient)(nil)

func TestIsRetryableRPCError(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"unavailable", status.Error(codes.Unavailable, "offline"), true},
		{"deadline", status.Error(codes.DeadlineExceeded, "timeout"), true},
		{"internal", status.Error(codes.Internal, "database unavailable"), true},
		{"context deadline", context.DeadlineExceeded, true},
		{"wrapped unavailable", fmt.Errorf("RPC: %w", status.Error(codes.Unavailable, "offline")), true},
		{"unauthenticated", status.Error(codes.Unauthenticated, "bad token"), false},
		{"permission denied", status.Error(codes.PermissionDenied, "denied"), false},
		{"invalid argument", status.Error(codes.InvalidArgument, "bad request"), false},
		{"failed precondition", status.Error(codes.FailedPrecondition, "not active"), false},
		{"canceled", status.Error(codes.Canceled, "canceled"), false},
		{"context canceled", context.Canceled, false},
		{"unknown error", errors.New("unknown"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := isRetryableRPCError(tt.err); got != tt.want {
				t.Errorf("isRetryableRPCError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// Проверяем восстановление всего Run: повторяем тот же URL,
// скачиваем страницу и отправляем результат только один раз.
func TestRunAcquireRetryRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, base := newRunTestCrawler(t)
		c.config.MaxPages = 1
		c.enqueue(runTestBaseURL + "/page")
		requests := setRunTestPages(t, c, map[string]runTestPage{
			"/page": {body: `<html><body><a href="/next">Next</a></body></html>`},
		})
		start := time.Now()
		client := &retryTestClient{fakeGRPCClient: base}
		client.acquire = func(ctx context.Context, attempt int) (*pb.AcquireURLResponse, error) {
			if attempt > 3 {
				t.Fatalf("unexpected attempt %d", attempt)
			}
			wantTime := start.Add([]time.Duration{0, time.Second, 3 * time.Second}[attempt-1])
			if !time.Now().Equal(wantTime) {
				t.Errorf("attempt %d at %v, want %v", attempt, time.Now(), wantTime)
			}
			deadline, ok := ctx.Deadline()
			if !ok || !deadline.Equal(time.Now().Add(acquireTimeout)) {
				t.Errorf("attempt %d: unexpected deadline %v", attempt, deadline)
			}
			switch attempt {
			case 1:
				return nil, status.Error(codes.Unavailable, "offline")
			case 2:
				return nil, status.Error(codes.Internal, "database unavailable")
			default:
				return base.acquireResponse, nil
			}
		}
		c.grpcClient = client
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := c.Run(ctx); err != nil {
			t.Fatalf("Run: %v", err)
		}
		assertRunTestURLs(t, base, *requests, runTestURLs("/page", "/page", "/page"), runTestURLs("/page"), runTestURLs("/page"))
		if c.frontier.Len() != 1 || c.frontier.queues[runTestBaseURL][0] != runTestBaseURL+"/next" {
			t.Errorf("frontier = %v, want only /next", c.frontier)
		}
	})
}

// Четыре неудачные попытки: паузы 1, 2, 4 секунды,
// затем возврат последней ошибки без дополнительного ожидания.
func TestAcquireURLRetryExhausted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, base := newRunTestCrawler(t)
		start := time.Now()
		lastErr := status.Error(codes.Internal, "database unavailable")
		client := &retryTestClient{fakeGRPCClient: base}
		client.acquire = func(ctx context.Context, attempt int) (*pb.AcquireURLResponse, error) {
			if attempt > 4 {
				t.Fatalf("unexpected attempt %d", attempt)
			}
			want := []time.Duration{0, time.Second, 3 * time.Second, 7 * time.Second}[attempt-1]
			if got := time.Since(start); got != want {
				t.Errorf("attempt %d: elapsed = %v, want %v", attempt, got, want)
			}
			return nil, lastErr
		}
		c.grpcClient = client
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		resp, err := c.acquireURLWithRetry(ctx, runTestBaseURL+"/page")
		if resp != nil || !errors.Is(err, lastErr) || status.Code(err) != codes.Internal {
			t.Fatalf(
				"response = %v, error = %v; want nil and wrapped Internal",
				resp, err,
			)
		}
		if len(base.acquireRequests) != 4 || time.Since(start) != 7*time.Second {
			t.Errorf("attempts = %d, elapsed = %v; want 4 and 7s", len(base.acquireRequests), time.Since(start))
		}
	})
}

func TestAcquireURLRetryPermanentError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, base := newRunTestCrawler(t)
		base.acquireErr = status.Error(codes.Unauthenticated, "bad token")
		base.acquireResponse = nil
		start := time.Now()
		resp, err := c.acquireURLWithRetry(context.Background(), runTestBaseURL+"/page")
		if resp != nil || !errors.Is(err, base.acquireErr) {
			t.Fatalf("response = %v, error = %v; want nil and original error", resp, err)
		}
		if len(base.acquireRequests) != 1 || time.Since(start) != 0 {
			t.Errorf("attempts = %d, elapsed = %v; want 1 and 0s", len(base.acquireRequests), time.Since(start))
		}
	})
}

// Отмена во время backoff, а не до первой попытки.
func TestAcquireURLRetryCanceledDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, base := newRunTestCrawler(t)
		base.acquireErr = status.Error(codes.Unavailable, "offline")
		base.acquireResponse = nil
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		start := time.Now()
		go func() {
			time.Sleep(500 * time.Millisecond)
			cancel()
		}()
		resp, err := c.acquireURLWithRetry(ctx, runTestBaseURL+"/page")
		if resp != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("response = %v, error = %v; want nil and context.Canceled", resp, err)
		}
		if len(base.acquireRequests) != 1 || time.Since(start) != 500*time.Millisecond {
			t.Errorf("attempts = %d, elapsed = %v; want 1 and 500ms", len(base.acquireRequests), time.Since(start))
		}
	})
}

// Истечение таймаута отдельного RPC не отменяет основной контекст.
func TestAcquireURLRetryRPCTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, base := newRunTestCrawler(t)
		start := time.Now()
		client := &retryTestClient{fakeGRPCClient: base}
		client.acquire = func(ctx context.Context, attempt int) (*pb.AcquireURLResponse, error) {
			if attempt == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			if attempt != 2 || ctx.Err() != nil {
				t.Fatalf("attempt %d: context error = %v", attempt, ctx.Err())
			}
			return base.acquireResponse, nil
		}
		c.grpcClient = client
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		resp, err := c.acquireURLWithRetry(ctx, runTestBaseURL+"/page")
		if err != nil || resp != base.acquireResponse {
			t.Fatalf("response = %v, error = %v; want successful acquire", resp, err)
		}
		if len(base.acquireRequests) != 2 || time.Since(start) != acquireTimeout+time.Second {
			t.Errorf("attempts = %d, elapsed = %v; want 2 and %v", len(base.acquireRequests), time.Since(start), acquireTimeout+time.Second)
		}
	})
}

func TestAcquireURLRetryParentDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, base := newRunTestCrawler(t)
		base.acquireErr = status.Error(codes.Unavailable, "offline")
		base.acquireResponse = nil
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		start := time.Now()
		resp, err := c.acquireURLWithRetry(ctx, runTestBaseURL+"/page")
		if resp != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("response = %v, error = %v; want nil and context.DeadlineExceeded", resp, err)
		}
		if len(base.acquireRequests) != 1 || time.Since(start) != 500*time.Millisecond {
			t.Errorf("attempts = %d, elapsed = %v; want 1 and 500ms", len(base.acquireRequests), time.Since(start))
		}
	})
}
