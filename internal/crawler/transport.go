package crawler

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

type SiteRateState struct {
	crawlDelay  time.Duration
	lastRequest time.Time
}

type RateLimitedTransport struct {
	transport http.RoundTripper
	limiter   *rate.Limiter
	userAgent string

	sites map[string]SiteRateState
}

var _ http.RoundTripper = (*RateLimitedTransport)(nil)

// SetCrawlDelay устанавливает задержку между
// HTTP-запросами к конкретному origin.
func (t *RateLimitedTransport) SetCrawlDelay(
	origin string,
	delay time.Duration,
) error {
	if err := t.checkSiteCapacity(origin); err != nil {
		return err
	}
	state := t.sites[origin]
	state.crawlDelay = delay
	t.sites[origin] = state

	return nil
}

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
		sites: make(map[string]SiteRateState),
	}, nil
}

func (t *RateLimitedTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	ctx := req.Context()
	origin := urlOrigin(req.URL)

	if err := t.checkSiteCapacity(origin); err != nil {
		if req.Body != nil {
			req.Body.Close()
		}

		return nil, err
	}

	// 1. Ожидаем разрешения конкретного сайта.
	if err := t.waitForSite(ctx, origin); err != nil {
		if req.Body != nil {
			req.Body.Close()
		}

		return nil, fmt.Errorf(
			"wait for site: %w", err,
		)
	}

	// 2. Ожидаем разрешения глобального Rate Limiter.
	if err := t.limiter.Wait(ctx); err != nil {
		if req.Body != nil {
			req.Body.Close()
		}

		return nil, fmt.Errorf(
			"wait for HTTP request: %w", err,
		)
	}

	// 3. Копируем запрос и устанавливаем User-Agent.
	req = req.Clone(ctx)

	if req.Header == nil {
		req.Header = make(http.Header)
	}

	req.Header.Set("User-Agent", t.userAgent)

	// 4. Запоминаем время начала запроса.
	state := t.sites[origin]
	state.lastRequest = time.Now()
	t.sites[origin] = state

	// 5. Выполняем настоящий HTTP-запрос.
	log.Printf("HTTP request: %s", req.URL)

	return t.transport.RoundTrip(req)
}

func (t *RateLimitedTransport) siteWait(
	origin string,
) time.Duration {
	state := t.sites[origin]

	if state.lastRequest.IsZero() ||
		state.crawlDelay <= 0 {
		return 0
	}

	nextRequest := state.lastRequest.Add(
		state.crawlDelay,
	)

	return max(0, time.Until(nextRequest))
}

// waitForSite ожидает истечения индивидуальной
// задержки перед следующим запросом к сайту.
func (t *RateLimitedTransport) waitForSite(
	ctx context.Context,
	origin string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	wait := t.siteWait(origin)

	if wait <= 0 {
		return nil
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()

	case <-timer.C:
		return ctx.Err()
	}
}

// WaitForURL ожидает разрешённого момента
// обращения к сайту перед получением аренды.
func (t *RateLimitedTransport) WaitForURL(
	ctx context.Context,
	rawURL string,
) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("parse URL: %w", err)
	}

	origin := urlOrigin(u)

	if err := t.checkSiteCapacity(origin); err != nil {
		return err
	}

	wait := t.siteWait(origin)

	if wait > maxPreAcquireWait {
		return fmt.Errorf(
			"crawl delay wait for %q is too long: %v",
			origin,
			wait,
		)
	}

	return t.waitForSite(ctx, origin)
}

// pruneSites удаляет устаревшие записи сайтов,
// не имеющих дополнительного Crawl-delay.
func (t *RateLimitedTransport) pruneSites() {
	now := time.Now()

	for origin, state := range t.sites {
		if state.crawlDelay > 0 {
			continue
		}

		if now.Sub(state.lastRequest) >= robotsTimeout {
			delete(t.sites, origin)
		}
	}
}

func (t *RateLimitedTransport) checkSiteCapacity(
	origin string,
) error {
	if _, exists := t.sites[origin]; exists {
		return nil
	}

	if len(t.sites) < maxTrackedOrigins {
		return nil
	}

	t.pruneSites()

	if len(t.sites) >= maxTrackedOrigins {
		return fmt.Errorf(
			"tracked origins limit reached",
		)
	}

	return nil
}
