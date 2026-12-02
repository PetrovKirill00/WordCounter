package crawler

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

type RateLimitedTransport struct {
	transport http.RoundTripper
	limiter   *rate.Limiter
	userAgent string
}

var _ http.RoundTripper = (*RateLimitedTransport)(nil)

func NewRateLimitedTransport(
	interval time.Duration,
	userAgent string,
) (*RateLimitedTransport, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("interval must be positive")
	}

	if strings.TrimSpace(userAgent) == "" {
		return nil, fmt.Errorf("user agent must not be empty")
	}

	return &RateLimitedTransport{
		transport: http.DefaultTransport,
		userAgent: userAgent,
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

	// RoundTripper не должен изменять исходный запрос.
	req = req.Clone(req.Context())
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.Header.Set("User-Agent", t.userAgent)

	// Выполняем настоящий HTTP-запрос.
	log.Printf("HTTP request: %s", req.URL)
	return t.transport.RoundTrip(req)
}
