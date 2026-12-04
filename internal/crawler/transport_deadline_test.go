package crawler

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

// Проверяем, что при приближении deadline
// Run не извлекает новые URL из frontier
// и не запрашивает лишние аренды.
func TestRunStopsWhenRequestBudgetExhausted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, grpcClient := newRunTestCrawler(t)

		httpCalls := 0

		transport := newTransportForTest(
			t,
			5*time.Second,
			robotsTestTransportFunc(
				func(req *http.Request) (*http.Response, error) {
					httpCalls++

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

		c.httpClient = &http.Client{
			Transport: transport,
		}

		// Подготавливаем три страницы.
		c.enqueue(runTestBaseURL + "/first")
		c.enqueue(runTestBaseURL + "/second")
		c.enqueue(runTestBaseURL + "/third")

		// Разрешён один запрос сразу.
		// Следующий возможен только через 5 секунд.
		// Но crawler должен завершиться через 2 секунды.
		ctx, cancel := context.WithTimeout(
			context.Background(),
			2*time.Second,
		)
		defer cancel()

		start := time.Now()

		err := c.Run(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unexpected Run error: %v", err)
		}

		if httpCalls != 1 {
			t.Fatalf("HTTP calls = %d, want 1", httpCalls)
		}

		if len(grpcClient.acquireRequests) != 1 {
			t.Fatalf(
				"AcquireURL calls = %d, want 1",
				len(grpcClient.acquireRequests),
			)
		}

		if len(grpcClient.submitRequests) != 1 {
			t.Fatalf(
				"SubmitResult calls = %d, want 1",
				len(grpcClient.submitRequests),
			)
		}

		// Две оставшиеся страницы не должны
		// быть извлечены из frontier.
		if c.frontier.Len() != 2 {
			t.Fatalf(
				"frontier size = %d, want 2",
				c.frontier.Len(),
			)
		}

		if elapsed := time.Since(start); elapsed != 2*time.Second {
			t.Fatalf("elapsed = %v, want 2s", elapsed)
		}
	})
}

// Проверяем защиту непосредственно перед
// получением аренды.
func TestProcessURLInsufficientRequestBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, grpcClient := newRunTestCrawler(t)

		httpCalls := 0

		transport := newTransportForTest(
			t,
			5*time.Second,
			robotsTestTransportFunc(
				func(req *http.Request) (*http.Response, error) {
					httpCalls++

					return transportTestResponse(
						req,
						http.StatusOK,
						"",
					), nil
				},
			),
		)

		c.httpClient = &http.Client{
			Transport: transport,
		}

		// Расходуем доступный токен Rate Limiter.
		transportTestGet(
			t,
			transport,
			runTestBaseURL+"/previous",
		)

		ctx, cancel := context.WithTimeout(
			context.Background(),
			2*time.Second,
		)
		defer cancel()

		_, err := c.processURL(
			ctx,
			runTestBaseURL+"/next",
		)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unexpected error: %v", err)
		}

		if httpCalls != 1 {
			t.Fatalf("HTTP calls = %d, want 1", httpCalls)
		}

		if len(grpcClient.acquireRequests) != 0 {
			t.Fatal("unexpected AcquireURL request")
		}

		if len(grpcClient.submitRequests) != 0 {
			t.Fatal("unexpected SubmitResult request")
		}
	})
}
