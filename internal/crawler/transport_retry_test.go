package crawler

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

// Проверяем запрет на повторный запрос, независимость origin и
// возобновление работы после истечения Retry-After.
func TestRateLimitedTransportRetryAfter(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		header string
		delay  time.Duration
	}{
		{"429 with header", http.StatusTooManyRequests, "600", 10 * time.Minute},
		{"503 without header", http.StatusServiceUnavailable, "", httpRetryMinDelay},
		{"429 short header", http.StatusTooManyRequests, "1", httpRetryMinDelay},
		{"503 invalid header", http.StatusServiceUnavailable, "invalid", httpRetryMinDelay},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const a = "https://a.example.test"
				const b = "https://b.example.test"
				calls := 0
				transport := newTransportForTest(t, time.Second, robotsTestTransportFunc(func(req *http.Request) (*http.Response, error) {
					calls++
					if calls == 1 {
						resp := transportTestResponse(req, tt.status, "busy")
						resp.Header.Set("Retry-After", tt.header)
						return resp, nil
					}
					return transportTestResponse(req, http.StatusOK, "ok"), nil
				}))
				start := time.Now()
				if err := transport.SetCrawlDelay(a, 15*time.Second); err != nil {
					t.Fatal(err)
				}
				resp, err := transport.RoundTrip(transportTestRequest(t, context.Background(), a+"/first"))
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != tt.status {
					t.Fatalf("status = %d, want %d", resp.StatusCode, tt.status)
				}
				state := transport.sites[a]
				if !state.retryAt.Equal(start.Add(tt.delay)) || !state.lastRequest.Equal(start) || state.crawlDelay != 15*time.Second {
					t.Fatalf("unexpected site state: %+v", state)
				}
				// Длительный запрет не должен приводить к получению аренды.
				if err := transport.WaitForURL(context.Background(), a+"/next"); err == nil {
					t.Fatal("expected wait limit error")
				}
				// Даже прямой запрос через транспорт не должен уйти до разрешённого времени.
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_, err = transport.RoundTrip(transportTestRequest(t, ctx, a+"/next"))
				if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
					t.Fatalf("blocked request: err=%v, calls=%d", err, calls)
				}
				// Другой origin не наследует запрет.
				transportTestGet(t, transport, b+"/page")
				if calls != 2 || !time.Now().Before(state.retryAt) {
					t.Fatalf("other origin: calls=%d, now=%v", calls, time.Now())
				}
				// Виртуальное время: запрос станет возможным без реального ожидания.
				transportTestGet(t, transport, a+"/next")
				if calls != 3 || !time.Now().Equal(state.retryAt) {
					t.Fatalf("resumed request: calls=%d, now=%v, want=%v", calls, time.Now(), state.retryAt)
				}
			})
		})
	}
}

func TestRateLimitedTransportRetryAfterOtherStatus(t *testing.T) {
	transport := newTransportForTest(t, time.Second, robotsTestTransportFunc(func(req *http.Request) (*http.Response, error) {
		resp := transportTestResponse(req, http.StatusNotFound, "")
		resp.Header.Set("Retry-After", "600")
		return resp, nil
	}))
	const origin = "https://example.test"
	transportTestGet(t, transport, origin+"/page")
	if !transport.sites[origin].retryAt.IsZero() {
		t.Fatal("404 must not set retryAt")
	}
}

func TestRateLimitedTransportSiteWaitMax(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		transport := newTransportForTest(t, time.Second, http.DefaultTransport)
		const origin = "https://example.test"
		now := time.Now()
		transport.sites[origin] = SiteRateState{lastRequest: now, crawlDelay: time.Minute, retryAt: now.Add(10 * time.Second)}
		if got := transport.siteWait(origin); got != time.Minute {
			t.Fatalf("siteWait = %v, want 1m", got)
		}
		state := transport.sites[origin]
		state.retryAt = now.Add(2 * time.Minute)
		transport.sites[origin] = state
		if got := transport.siteWait(origin); got != 2*time.Minute {
			t.Fatalf("siteWait = %v, want 2m", got)
		}
		if err := transport.SetCrawlDelay(origin, 0); err != nil {
			t.Fatal(err)
		}
		if got := transport.siteWait(origin); got != 2*time.Minute {
			t.Fatalf("reset Crawl-delay changed Retry-After: %v", got)
		}
	})
}

func TestRateLimitedTransportPruneRetryAfter(t *testing.T) {
	transport := newTransportForTest(t, time.Second, http.DefaultTransport)
	now := time.Now()
	transport.sites["active"] = SiteRateState{lastRequest: now.Add(-time.Hour), retryAt: now.Add(time.Hour)}
	transport.sites["expired"] = SiteRateState{lastRequest: now.Add(-time.Hour), retryAt: now.Add(-time.Minute)}
	transport.sites["crawl-delay"] = SiteRateState{lastRequest: now.Add(-time.Hour), crawlDelay: time.Second}
	transport.sites["recent"] = SiteRateState{lastRequest: now}
	transport.pruneSites()
	if _, ok := transport.sites["expired"]; ok {
		t.Fatal("expired restriction retained")
	}
	for _, origin := range []string{"active", "crawl-delay", "recent"} {
		if _, ok := transport.sites[origin]; !ok {
			t.Errorf("removed protected origin %q", origin)
		}
	}
}
