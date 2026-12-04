package crawler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
)

// Проверяем, что после первого HTTP 403:
// 1. Origin блокируется.
// 2. Последующие HTTP-запросы не выполняются.
// 3. Блокировка сохраняется после очистки кеша.
// 4. Другие origin продолжают работать.
func TestRateLimitedTransportBlocksForbidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()

		const a = "https://a.example.test"
		const b = "https://b.example.test"

		calls := 0

		transport := newTransportForTest(
			t,
			time.Second,
			robotsTestTransportFunc(
				func(req *http.Request) (*http.Response, error) {
					calls++

					status := http.StatusOK
					if urlOrigin(req.URL) == a {
						status = http.StatusForbidden
					}

					return transportTestResponse(
						req, status, "",
					), nil
				},
			),
		)

		// Изначально origin не заблокирован.
		if transport.IsOriginBlocked(a + "/first") {
			t.Fatal("origin must not be blocked initially")
		}

		// Выполняем первый запрос и получаем 403.
		resp, err := transport.RoundTrip(
			transportTestRequest(t, ctx, a+"/first"),
		)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("unexpected status: %d", resp.StatusCode)
		}

		if !transport.IsOriginBlocked(a + "/second") {
			t.Fatal("origin must be blocked after HTTP 403")
		}

		// Проверка перед получением аренды должна
		// сообщать о блокировке.
		if err := transport.WaitForURL(ctx, a+"/second"); err == nil {
			t.Fatal("WaitForURL must reject blocked origin")
		}

		// Прямой HTTP-запрос также должен быть запрещён.
		resp, err = transport.RoundTrip(
			transportTestRequest(t, ctx, a+"/second"),
		)
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil {
			t.Fatal("expected blocked origin error")
		}

		if calls != 1 {
			t.Fatalf("HTTP calls = %d, want 1", calls)
		}

		// Перематываем виртуальное время и очищаем кеш.
		time.Sleep(24 * time.Hour)
		transport.pruneSites()

		if !transport.IsOriginBlocked(a + "/third") {
			t.Fatal("pruneSites removed blocked origin")
		}

		resp, err = transport.RoundTrip(
			transportTestRequest(t, ctx, a+"/third"),
		)
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil {
			t.Fatal("origin must remain blocked")
		}

		if calls != 1 {
			t.Fatalf("HTTP calls = %d, want 1", calls)
		}

		// Другой origin должен продолжить работать.
		if transport.IsOriginBlocked(b + "/page") {
			t.Fatal("another origin must not be blocked")
		}

		resp, err = transport.RoundTrip(
			transportTestRequest(t, ctx, b+"/page"),
		)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("unexpected status: %d", resp.StatusCode)
		}

		if calls != 2 {
			t.Fatalf("HTTP calls = %d, want 2", calls)
		}
	})
}

// Вспомогательный RobotsChecker, который позволяет
// подсчитывать количество проверок robots.txt.
type blockTestRobotsChecker struct {
	calls int
}

func (r *blockTestRobotsChecker) Allowed(
	ctx context.Context,
	rawURL string,
) (bool, error) {
	r.calls++
	return true, nil
}

// Проверяем, что processURL пропускает заблокированный
// origin до проверки robots.txt и получения аренды.
func TestProcessURLSkipsBlockedOrigin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()

		const a = "https://a.example.test"
		const b = "https://b.example.test"

		httpCalls := 0

		transport := newTransportForTest(
			t,
			time.Second,
			robotsTestTransportFunc(
				func(req *http.Request) (*http.Response, error) {
					httpCalls++

					if urlOrigin(req.URL) == a {
						return transportTestResponse(
							req,
							http.StatusForbidden,
							"Forbidden",
						), nil
					}

					resp := transportTestResponse(
						req,
						http.StatusOK,
						"<html><body>Hello world</body></html>",
					)

					resp.Header.Set("Content-Type", "text/html")

					return resp, nil
				},
			),
		)

		grpcClient := &fakeGRPCClient{
			acquireResponse: &pb.AcquireURLResponse{
				Status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
				LeaseId: "test-lease",
			},
		}

		robots := &blockTestRobotsChecker{}

		c := New(
			Config{CrawlerID: "test-crawler"},
			grpcClient,
			&http.Client{Transport: transport},
			nil,
			robots,
		)

		// Первая страница возвращает HTTP 403.
		_, err := c.processURL(ctx, a+"/first")
		if err == nil || !strings.Contains(err.Error(), "403") {
			t.Fatalf("expected HTTP 403 error, got %v", err)
		}

		if !transport.IsOriginBlocked(a) {
			t.Fatal("origin must be blocked")
		}

		if len(grpcClient.acquireRequests) != 1 {
			t.Fatal("expected one AcquireURL request")
		}

		if len(grpcClient.submitRequests) != 0 {
			t.Fatal("failed page must not be submitted")
		}

		if httpCalls != 1 || robots.calls != 1 {
			t.Fatalf(
				"unexpected calls: HTTP=%d, robots=%d",
				httpCalls, robots.calls,
			)
		}

		// Последующие URL должны пропускаться.
		for _, path := range []string{
			"/second",
			"/third",
			"/fourth",
		} {
			links, err := c.processURL(ctx, a+path)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(links) != 0 {
				t.Fatalf("unexpected links: %v", links)
			}
		}

		// Ни одного нового запроса быть не должно.
		if httpCalls != 1 {
			t.Fatalf("HTTP calls = %d, want 1", httpCalls)
		}

		if robots.calls != 1 {
			t.Fatalf("robots calls = %d, want 1", robots.calls)
		}

		if len(grpcClient.acquireRequests) != 1 {
			t.Fatal("blocked origin must not acquire URLs")
		}

		if len(grpcClient.submitRequests) != 0 {
			t.Fatal("blocked origin must not submit results")
		}

		// Проверяем обработку другого сайта.
		_, err = c.processURL(ctx, b+"/page")
		if err != nil {
			t.Fatalf("another origin failed: %v", err)
		}

		if httpCalls != 2 {
			t.Fatalf("HTTP calls = %d, want 2", httpCalls)
		}

		if robots.calls != 2 {
			t.Fatalf("robots calls = %d, want 2", robots.calls)
		}

		if len(grpcClient.acquireRequests) != 2 {
			t.Fatal("expected two AcquireURL requests")
		}

		if len(grpcClient.submitRequests) != 1 {
			t.Fatal("expected one SubmitResult request")
		}

		if grpcClient.submitRequests[0].GetUrl() != b+"/page" {
			t.Fatal("unexpected submitted URL")
		}
	})
}
