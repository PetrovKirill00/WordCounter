package crawler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

var errSiteWaitTooLong = errors.New("site wait is too long")

type SiteRateState struct {
	crawlDelay  time.Duration
	lastRequest time.Time
	retryAt     time.Time
	blocked     bool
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

	baseTransport := http.DefaultTransport.(*http.Transport).Clone()

	baseTransport.Proxy = nil
	baseTransport.DialContext = safeDialContext

	return &RateLimitedTransport{
		transport: baseTransport,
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
	slog.Debug(
		"HTTP request",
		"method", req.Method,
		"url", req.URL.String(),
	)

	resp, err := t.transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	// 6. Учитываем временный запрет на обращения к origin.
	switch resp.StatusCode {
	case http.StatusForbidden:
		state := t.sites[origin]
		state.blocked = true
		t.sites[origin] = state

		slog.Warn(
			"origin blocked until restart",
			"origin", origin,
			"status", resp.StatusCode,
		)
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		retryAt := retryAfterAt(
			time.Now(),
			resp.Header.Get("Retry-After"),
			httpRetryMinDelay,
		)

		state := t.sites[origin]
		if retryAt.After(state.retryAt) {
			state.retryAt = retryAt
			t.sites[origin] = state
		}

		slog.Warn(
			"HTTP cooldown",
			"origin", origin,
			"status", resp.StatusCode,
			"retry_at", state.retryAt.Format("15:04:05"),
			"retry_in", time.Until(state.retryAt).Round(time.Second),
		)
	}

	return resp, nil
}

func (t *RateLimitedTransport) siteWait(
	origin string,
) time.Duration {
	state := t.sites[origin]

	nextRequest := state.retryAt

	if !state.lastRequest.IsZero() &&
		state.crawlDelay > 0 {

		crawlDelayUntil := state.lastRequest.Add(
			state.crawlDelay,
		)

		if crawlDelayUntil.After(nextRequest) {
			nextRequest = crawlDelayUntil
		}
	}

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

	if t.sites[origin].blocked {
		return fmt.Errorf(
			"origin %q is blocked until restart",
			origin,
		)
	}

	wait := t.siteWait(origin)

	if wait <= 0 {
		return nil
	}

	slog.Debug(
		"waiting for site",
		"origin", origin,
		"duration", wait.Round(time.Millisecond),
	)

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
			"%w: origin=%q, wait=%v",
			errSiteWaitTooLong,
			origin,
			wait,
		)
	}

	if err := t.waitForSite(ctx, origin); err != nil {
		return err
	}

	return t.WaitForRequestBudget(ctx)
}

// pruneSites удаляет устаревшие записи сайтов,
// не имеющих дополнительного Crawl-delay или действующего Retry-After.
func (t *RateLimitedTransport) pruneSites() {
	now := time.Now()

	for origin, state := range t.sites {

		if state.blocked {
			continue
		}

		if state.crawlDelay > 0 {
			continue
		}

		if state.retryAt.After(now) {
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

// IsOriginBlocked проверяет, запрещены ли
// обращения к origin до перезапуска crawler.
func (t *RateLimitedTransport) IsOriginBlocked(
	rawURL string,
) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}

	return t.sites[urlOrigin(u)].blocked
}

// WaitForRequestBudget ожидает завершения контекста,
// если до его deadline Rate Limiter уже не сможет
// разрешить ни одного HTTP-запроса.
func (t *RateLimitedTransport) WaitForRequestBudget(
	ctx context.Context,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	deadline, ok := ctx.Deadline()
	if !ok {
		return nil
	}

	if t.limiter.TokensAt(deadline) < 1 {
		<-ctx.Done()
		return ctx.Err()
	}

	return nil
}

// OriginAvailability сообщает о состоянии origin без ожидания и I/O.
// origin должен совпадать с ключом, полученным через urlOrigin.
// Глобальный Rate Limiter здесь не учитывается: он действует для всех origin.
func (t *RateLimitedTransport) OriginAvailability(origin string) (time.Duration, bool) {
	return t.siteWait(origin), t.sites[origin].blocked
}
