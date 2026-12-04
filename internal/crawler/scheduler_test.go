package crawler

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Проверяем реальные ответы 503 и 403, переход к готовому origin,
// сохранение отложенной очереди и возобновление после cooldown.
func TestRunSchedulerCooldownAndBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newRunTestCrawler(t)
		c.config.MaxPages = 5
		a, b, d := frontierA, frontierB, frontierC
		start := time.Now()
		var requests []string
		var sentAt []time.Duration
		transport := newTransportForTest(t, 5*time.Second, robotsTestTransportFunc(func(req *http.Request) (*http.Response, error) {
			u := req.URL.String()
			requests = append(requests, u)
			sentAt = append(sentAt, time.Since(start))
			status := http.StatusOK
			switch u {
			case a + "/1":
				status = http.StatusServiceUnavailable
			case b + "/1":
				status = http.StatusForbidden
			}
			resp := transportTestResponse(req, status, "<html><body>Hello</body></html>")
			resp.Header.Set("Content-Type", "text/html")
			return resp, nil
		}))
		c.httpClient = &http.Client{Transport: transport}
		for _, u := range []string{a + "/1", a + "/2", b + "/1", b + "/2", d + "/1", d + "/2"} {
			c.enqueue(u)
		}
		if err := c.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		want := []string{a + "/1", b + "/1", d + "/1", d + "/2", a + "/2"}
		assertRunTestURLs(t, client, requests, want, want, []string{d + "/1", d + "/2", a + "/2"})
		if !slices.Equal(sentAt, []time.Duration{0, 5 * time.Second, 10 * time.Second, 15 * time.Second, httpRetryMinDelay}) {
			t.Fatalf("sentAt=%v", sentAt)
		}
		if c.frontier.Len() != 0 {
			t.Fatal("frontier not empty")
		}
		c.enqueue(b + "/new")
		if c.frontier.Len() != 0 {
			t.Fatal("blocked origin accepted again")
		}
		if _, ok := c.seen[b+"/new"]; ok {
			t.Fatal("rejected URL added to seen")
		}
	})
}

func TestRunSchedulerCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newRunTestCrawler(t)
		transport := newTransportForTest(t, time.Second, robotsTestTransportFunc(func(req *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected HTTP request: %s", req.URL)
			return nil, nil
		}))
		transport.sites[frontierA] = SiteRateState{retryAt: time.Now().Add(time.Hour)}
		c.httpClient = &http.Client{Transport: transport}
		c.enqueue(frontierA + "/1")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		start := time.Now()
		if err := c.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run=%v", err)
		}
		if time.Since(start) != 2*time.Second || c.frontier.Len() != 1 || len(client.acquireRequests) != 0 || len(client.submitRequests) != 0 {
			t.Fatal("unexpected work during cooldown")
		}
	})
}

func TestOriginAvailabilityCombinesLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _ := newRunTestCrawler(t)
		transport := newTransportForTest(t, time.Second, http.DefaultTransport)
		c.httpClient = &http.Client{Transport: transport}
		now := time.Now()
		transport.sites[frontierA] = SiteRateState{lastRequest: now, crawlDelay: 15 * time.Second}
		robots := NewRobotsCache(c.httpClient, "WordCount")
		c.robots = robots
		if w, blocked := c.originAvailability(frontierA); w != 15*time.Second || blocked {
			t.Fatalf("crawl delay=%v blocked=%v", w, blocked)
		}
		robots.entries[frontierA] = RobotsEntry{loadErr: errors.New("robots unavailable"), expiresAt: now.Add(time.Minute)}
		if w, blocked := c.originAvailability(frontierA); w != time.Minute || blocked {
			t.Fatalf("robots wait=%v blocked=%v", w, blocked)
		}
		time.Sleep(time.Minute)
		if w, blocked := c.originAvailability(frontierA); w != 0 || blocked {
			t.Fatalf("expired wait=%v blocked=%v", w, blocked)
		}
	})
}
