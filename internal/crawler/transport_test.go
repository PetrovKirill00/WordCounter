package crawler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const transportTestUserAgent = "WordCount/1.0 (test)"

// Используем существующий адаптер robotsTestTransportFunc: реальные
// RateLimitedTransport и rate.Limiter, но без сетевых соединений.
func newTransportForTest(t *testing.T, interval time.Duration, base http.RoundTripper) *RateLimitedTransport {
	t.Helper()
	transport, err := NewRateLimitedTransport(interval, transportTestUserAgent)
	if err != nil {
		t.Fatal(err)
	}
	transport.transport = base
	return transport
}

func transportTestResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func transportTestRequest(t *testing.T, ctx context.Context, rawURL string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func transportTestGet(t *testing.T, transport *RateLimitedTransport, rawURL string) {
	t.Helper()
	resp, err := transport.RoundTrip(transportTestRequest(t, context.Background(), rawURL))
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRateLimitedTransportConstructor(t *testing.T) {
	for _, tt := range []struct {
		name     string
		interval time.Duration
		agent    string
		wantErr  bool
	}{
		{"valid", 5 * time.Second, transportTestUserAgent, false},
		{"zero interval", 0, transportTestUserAgent, true},
		{"negative interval", -time.Second, transportTestUserAgent, true},
		{"empty user agent", time.Second, "", true},
		{"whitespace user agent", time.Second, " \t", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			transport, err := NewRateLimitedTransport(tt.interval, tt.agent)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected constructor error")
				}
				return
			}
			if err != nil || transport == nil {
				t.Fatalf("constructor = (%v, %v)", transport, err)
			}
			if transport.sites == nil || transport.limiter == nil || transport.transport == nil {
				t.Fatal("transport dependencies were not initialized")
			}
		})
	}
}

func TestRateLimitedTransportSetCrawlDelay(t *testing.T) {
	transport, err := NewRateLimitedTransport(5*time.Second, transportTestUserAgent)
	if err != nil {
		t.Fatal(err)
	}
	const a, b = "https://a.example.test", "https://b.example.test"
	last := time.Now()
	transport.sites[a] = SiteRateState{lastRequest: last}
	transport.SetCrawlDelay(b, 30*time.Second)
	for _, delay := range []time.Duration{15 * time.Second, 60 * time.Second, 0} {
		transport.SetCrawlDelay(a, delay)
		state := transport.sites[a]
		if state.crawlDelay != delay || !state.lastRequest.Equal(last) {
			t.Errorf("state A = %+v, want delay %v and unchanged lastRequest", state, delay)
		}
		if got := transport.sites[b]; got.crawlDelay != 30*time.Second || !got.lastRequest.IsZero() {
			t.Errorf("state B unexpectedly changed: %+v", got)
		}
	}
}

// Виртуальное время позволяет использовать реальные интервалы 5 и 15 с.
// Проверяем фактический момент передачи запроса нижележащему транспорту.
func TestRateLimitedTransportIntervals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var sentAt []time.Duration
		transport := newTransportForTest(t, 5*time.Second, robotsTestTransportFunc(
			func(req *http.Request) (*http.Response, error) {
				sentAt = append(sentAt, time.Since(start))
				return transportTestResponse(req, http.StatusOK, "OK"), nil
			},
		))
		const a, b = "https://a.example.test", "https://b.example.test"
		transport.SetCrawlDelay(a, 15*time.Second)
		transport.SetCrawlDelay(b, 2*time.Second) // Глобальные 5 с строже.

		for i, tt := range []struct {
			url, origin string
			at          time.Duration
		}{
			{a + "/first", a, 0},
			{b + "/first", b, 5 * time.Second},
			{b + "/second", b, 10 * time.Second},
			{"https://A.EXAMPLE.TEST:443/second?x=1", a, 15 * time.Second},
			{a + "/third", a, 30 * time.Second},
			{b + "/third", b, 35 * time.Second},
		} {
			transportTestGet(t, transport, tt.url)
			if len(sentAt) != i+1 {
				t.Fatalf("requests sent = %d, want %d", len(sentAt), i+1)
			}
			// rate.Limiter использует float64: допускаем округление
			// до микросекунды, но не реальное нарушение задержки.
			if diff := sentAt[i] - tt.at; diff < -time.Microsecond || diff > time.Microsecond {
				t.Errorf("request %s sent at %v, want %v", tt.url, sentAt[i], tt.at)
			}
			if got := transport.sites[tt.origin].lastRequest; !got.Equal(start.Add(sentAt[i])) {
				t.Errorf("lastRequest for %s = %v, want %v", tt.origin, got, start.Add(sentAt[i]))
			}
		}
		if len(transport.sites) != 2 {
			t.Errorf("origin count = %d, want 2", len(transport.sites))
		}
	})
}

func TestRateLimitedTransportUserAgentAndState(t *testing.T) {
	const origin = "https://example.test"
	cause := errors.New("network failure")
	calls := 0
	transport := newTransportForTest(t, time.Second, robotsTestTransportFunc(
		func(req *http.Request) (*http.Response, error) {
			calls++
			if got := req.UserAgent(); got != transportTestUserAgent {
				t.Errorf("User-Agent = %q, want %q", got, transportTestUserAgent)
			}
			return nil, cause
		},
	))
	req := transportTestRequest(t, context.Background(), origin+"/page")
	req.Header.Set("User-Agent", "original-agent")
	before := time.Now()
	resp, err := transport.RoundTrip(req)
	if resp != nil || !errors.Is(err, cause) || calls != 1 {
		t.Fatalf("RoundTrip = (%v, %v), calls = %d", resp, err, calls)
	}
	if got := req.UserAgent(); got != "original-agent" {
		t.Errorf("original request was modified: User-Agent = %q", got)
	}
	// Даже неудачная попытка учитывается, а задержка ещё не известна.
	state, ok := transport.sites[origin]
	if !ok || state.lastRequest.Before(before) || state.lastRequest.After(time.Now()) || state.crawlDelay != 0 {
		t.Errorf("unexpected state after failed request: %+v", state)
	}
}

// Тело запроса должно закрываться даже при отказе до отправки.
type transportTestBody struct {
	io.Reader
	closed bool
}

func (b *transportTestBody) Close() error {
	b.closed = true
	return nil
}

func TestRateLimitedTransportCanceledWait(t *testing.T) {
	for _, tt := range []struct {
		name      string
		siteDelay time.Duration
		interval  time.Duration
		deadline  bool
		wantCause error
		wantStage string
	}{
		{"site cancellation", time.Minute, time.Second, false, context.Canceled, "wait for site"},
		{"site deadline", time.Minute, time.Second, true, context.DeadlineExceeded, "wait for site"},
		{"global cancellation", 0, time.Minute, false, context.Canceled, "wait for HTTP request"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const origin = "https://example.test"
				calls := 0
				transport := newTransportForTest(t, tt.interval, robotsTestTransportFunc(
					func(req *http.Request) (*http.Response, error) {
						calls++
						if req.Body != nil {
							_ = req.Body.Close()
						}
						return transportTestResponse(req, http.StatusOK, "OK"), nil
					},
				))
				transport.SetCrawlDelay(origin, tt.siteDelay)
				transportTestGet(t, transport, origin+"/first")
				last := transport.sites[origin].lastRequest
				start := time.Now()

				var ctx context.Context
				var cancel context.CancelFunc
				if tt.deadline {
					ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
				} else {
					ctx, cancel = context.WithCancel(context.Background())
					go func() {
						time.Sleep(2 * time.Second)
						cancel()
					}()
				}
				defer cancel()
				body := &transportTestBody{Reader: strings.NewReader("test body")}
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/second", body)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := transport.RoundTrip(req)
				if resp != nil {
					_ = resp.Body.Close()
					t.Error("unexpected response")
				}
				if !errors.Is(err, tt.wantCause) || !strings.Contains(err.Error(), tt.wantStage) {
					t.Errorf("error = %v, want %s: %v", err, tt.wantStage, tt.wantCause)
				}
				if got := time.Since(start); got != 2*time.Second {
					t.Errorf("wait = %v, want 2s", got)
				}
				if calls != 1 || !body.closed || !transport.sites[origin].lastRequest.Equal(last) {
					t.Errorf("canceled attempt: calls=%d, body closed=%v, state=%+v", calls, body.closed, transport.sites[origin])
				}
			})
		})
	}
}

// Проверяем настоящую связку двух клиентов, RobotsCache и транспорта.
// Задержка начинает действовать уже после первого запроса robots.txt,
// а также сохраняется при перенаправлении обычной страницы.
func TestRateLimitedTransportRobotsRedirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const origin = "https://example.test"
		start := time.Now()
		var paths []string
		var times []time.Duration
		transport := newTransportForTest(t, 5*time.Second, robotsTestTransportFunc(
			func(req *http.Request) (*http.Response, error) {
				paths = append(paths, req.URL.Path)
				times = append(times, time.Since(start))
				switch req.URL.Path {
				case "/robots.txt":
					return transportTestResponse(req, http.StatusOK, "User-agent: WordCount\nCrawl-delay: 15\nDisallow: /private/\n"), nil
				case "/start":
					resp := transportTestResponse(req, http.StatusFound, "")
					resp.Header.Set("Location", "/article")
					return resp, nil
				case "/article":
					return transportTestResponse(req, http.StatusOK, "article"), nil
				default:
					return nil, errors.New("unexpected request: " + req.URL.String())
				}
			},
		))
		serviceClient := &http.Client{Transport: transport}
		cache := NewRobotsCache(serviceClient, "WordCount")
		cache.SetCrawlDelayHandler(transport.SetCrawlDelay)
		pageClient := &http.Client{Transport: transport, CheckRedirect: RobotsRedirectPolicy(cache)}
		allowed, err := cache.Allowed(context.Background(), origin+"/start")
		if err != nil || !allowed {
			t.Fatalf("Allowed = (%v, %v)", allowed, err)
		}
		if got := transport.sites[origin].crawlDelay; got != 15*time.Second {
			t.Fatalf("transport crawlDelay = %v, want 15s", got)
		}
		// Не используем fetchURL: его 20-секундный таймаут пока не
		// рассчитан на два последовательных ожидания по 15 секунд.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		resp, err := pageClient.Do(transportTestRequest(t, ctx, origin+"/start"))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Request.URL.String() != origin+"/article" {
			t.Errorf("unexpected final response: %+v", resp)
		}
		wantPaths := []string{"/robots.txt", "/start", "/article"}
		wantTimes := []time.Duration{0, 15 * time.Second, 30 * time.Second}
		if len(paths) != len(wantPaths) {
			t.Fatalf("HTTP requests = %v, want %v", paths, wantPaths)
		}
		for i := range wantPaths {
			if paths[i] != wantPaths[i] || times[i] != wantTimes[i] {
				t.Errorf("request %d = %s at %v, want %s at %v", i, paths[i], times[i], wantPaths[i], wantTimes[i])
			}
		}
	})
}

// Обновление правил меняет задержку, удаление директивы её сбрасывает,
// а ошибка загрузки не должна отменять прежнее ограничение.
func TestRateLimitedTransportRobotsRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const origin = "https://example.test"
		status := http.StatusOK
		rules := "User-agent: WordCount\nCrawl-delay: 10\nDisallow: /private/\n"
		calls := 0
		transport := newTransportForTest(t, time.Second, robotsTestTransportFunc(
			func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Path != "/robots.txt" {
					t.Errorf("unexpected request: %s", req.URL)
				}
				return transportTestResponse(req, status, rules), nil
			},
		))
		cache := NewRobotsCache(&http.Client{Transport: transport}, "WordCount")
		updates := 0
		cache.SetCrawlDelayHandler(
			func(origin string, delay time.Duration) error {
				updates++
				return transport.SetCrawlDelay(origin, delay)
			},
		)
		for i, tt := range []struct {
			status    int
			rules     string
			wantDelay time.Duration
			wantErr   bool
			updates   int
		}{
			{http.StatusOK, rules, 10 * time.Second, false, 1},
			{http.StatusOK, "User-agent: WordCount\nCrawl-delay: 15\nDisallow: /private/\n", 15 * time.Second, false, 2},
			{http.StatusServiceUnavailable, "", 15 * time.Second, true, 2},
			{http.StatusOK, "User-agent: WordCount\nDisallow: /private/\n", 0, false, 3},
			{http.StatusOK, rules, 10 * time.Second, false, 4},
			{http.StatusNotFound, "", 0, false, 5},
		} {
			status, rules = tt.status, tt.rules
			// После 503 транспорт сохраняет запрет на новые запросы.
			// Продвигаем виртуальные часы, прежде чем имитировать обновление.
			if wait := time.Until(transport.sites[origin].retryAt); wait > 0 {
				time.Sleep(wait)
			}
			if i > 0 {
				entry := cache.entries[origin]
				entry.expiresAt = time.Now().Add(-time.Second)
				cache.entries[origin] = entry
			}
			for _, path := range []string{"/a", "/b"} {
				allowed, err := cache.Allowed(context.Background(), origin+path)
				if (err != nil) != tt.wantErr || allowed == tt.wantErr {
					t.Fatalf("step %d: Allowed = (%v, %v), want error=%v", i, allowed, err, tt.wantErr)
				}
				if got := transport.sites[origin].crawlDelay; got != tt.wantDelay {
					t.Errorf("step %d: crawlDelay = %v, want %v", i, got, tt.wantDelay)
				}
				if updates != tt.updates || calls != i+1 {
					t.Errorf("step %d: updates=%d, HTTP calls=%d, want %d, %d", i, updates, calls, tt.updates, i+1)
				}
			}
		}
	})
}
