package crawler

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Проверяем запасную защиту processURL без предварительного выбора
// origin: скрываем только новый интерфейс состояния планировщика.
type loggingTestTransport interface {
	http.RoundTripper
	URLWaiter
	OriginBlockChecker
	RequestBudgetWaiter
}

func TestRunExpectedSkipsLogAtDebug(t *testing.T) {
	// Перенаправляем логи в буфер.
	var logs bytes.Buffer

	previousLogger := slog.Default()
	defer slog.SetDefault(previousLogger)

	slog.SetDefault(
		slog.New(slog.NewTextHandler(
			&logs,
			&slog.HandlerOptions{
				Level: slog.LevelDebug,
			},
		)),
	)

	synctest.Test(t, func(t *testing.T) {
		c, grpcClient := newRunTestCrawler(t)
		c.config.MaxPages = 4

		const a = "https://a.example.test"
		const b = "https://b.example.test"

		httpCalls := 0

		transport := newTransportForTest(
			t,
			5*time.Second,
			robotsTestTransportFunc(
				func(req *http.Request) (*http.Response, error) {
					httpCalls++

					var status int

					switch {
					case urlOrigin(req.URL) == a &&
						req.URL.Path == "/robots.txt":

						// Разрешаем обход origin A.
						status = http.StatusNotFound

					case urlOrigin(req.URL) == a &&
						req.URL.Path == "/first":

						// Устанавливаем cooldown для A.
						status = http.StatusServiceUnavailable

					case urlOrigin(req.URL) == b &&
						req.URL.Path == "/robots.txt":

						// Ошибка загрузки robots.txt для B.
						status = http.StatusInternalServerError

					default:
						t.Fatalf(
							"unexpected HTTP request: %s",
							req.URL,
						)
						return nil, nil
					}

					return transportTestResponse(
						req, status, "",
					), nil
				},
			),
		)

		c.httpClient = &http.Client{
			Transport: struct{ loggingTestTransport }{transport},
		}

		robots := NewRobotsCache(
			c.httpClient,
			"WordCount",
		)
		robots.SetCrawlDelayHandler(
			transport.SetCrawlDelay,
		)

		c.robots = struct{ RobotsChecker }{robots}

		// Round Robin: A/first, B/first, A/second, B/second.
		c.enqueue(a + "/first")
		c.enqueue(a + "/second")
		c.enqueue(b + "/first")
		c.enqueue(b + "/second")

		if err := c.Run(context.Background()); err != nil {
			t.Fatalf("unexpected Run error: %v", err)
		}

		if httpCalls != 3 {
			t.Fatalf(
				"HTTP calls = %d, want 3",
				httpCalls,
			)
		}

		if len(grpcClient.acquireRequests) != 1 {
			t.Fatalf(
				"AcquireURL calls = %d, want 1",
				len(grpcClient.acquireRequests),
			)
		}

		if len(grpcClient.submitRequests) != 0 {
			t.Fatal("unexpected SubmitResult request")
		}

		output := logs.String()

		// Первоначальные ошибки должны быть WARN.
		warnings := strings.Count(
			output,
			`level=WARN msg="page processing failed"`,
		)

		if warnings != 2 {
			t.Fatalf(
				"page warnings = %d, want 2\n%s",
				warnings,
				output,
			)
		}

		// Повторные пропуски должны быть DEBUG.
		skips := strings.Count(
			output,
			`level=DEBUG msg="page skipped"`,
		)

		if skips != 2 {
			t.Fatalf(
				"page skips = %d, want 2\n%s",
				skips,
				output,
			)
		}
	})
}
