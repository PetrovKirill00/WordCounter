package crawler

import (
	"fmt"
	"log"
	"net/http"
	"time"

	"golang.org/x/time/rate"
)

type RateLimitedTransport struct {
	transport http.RoundTripper
	limiter   *rate.Limiter
}

var _ http.RoundTripper = (*RateLimitedTransport)(nil)

func NewRateLimitedTransport(
	interval time.Duration,
) (*RateLimitedTransport, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("interval must be positive")
	}

	return &RateLimitedTransport{
		transport: http.DefaultTransport,
		limiter: rate.NewLimiter(
			rate.Every(interval),
			httpRequestBurst,
		),
	}, nil
}

func (t *RateLimitedTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	// Ожидаем разрешения на выполнение запроса.
	if err := t.limiter.Wait(req.Context()); err != nil {
		if req.Body != nil {
			req.Body.Close()
		}

		return nil, fmt.Errorf(
			"wait for HTTP request: %w", err,
		)
	}

	// Выполняем настоящий HTTP-запрос.
	log.Printf("HTTP request: %s", req.URL)
	return t.transport.RoundTrip(req)
}
