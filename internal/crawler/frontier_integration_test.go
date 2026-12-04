package crawler

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestCrawlerFrontierLimitsAndSeen(t *testing.T) {
	c := New(Config{MaxFrontier: 2, MaxURLsPerOrigin: 1, MaxSeen: 10}, nil, nil, nil, nil)
	c.enqueue(frontierA + "/1")
	c.enqueue(frontierA + "/2") // Лимит origin.
	c.enqueue(frontierB + "/1")
	c.enqueue(frontierC + "/1") // Общий лимит.
	for _, rawURL := range []string{frontierA + "/2", frontierC + "/1"} {
		if _, ok := c.seen[rawURL]; ok {
			t.Fatalf("rejected URL %q was added to seen", rawURL)
		}
	}
	if got, ok := c.frontier.Pop(); !ok || got != frontierA+"/1" {
		t.Fatalf("first Pop = (%q, %v)", got, ok)
	}
	c.enqueue(frontierA + "/2") // Теперь место освободилось.
	c.enqueue(frontierA + "/1") // Уже обработанный URL остаётся в seen.
	assertFrontierOrder(t, c.frontier, frontierB+"/1", frontierA+"/2")
}

func TestCrawlerFrontierSeenReset(t *testing.T) {
	c := New(Config{MaxFrontier: 10, MaxSeen: 2}, nil, nil, nil, nil)
	if c.config.MaxURLsPerOrigin != defaultMaxURLsPerOrigin {
		t.Fatalf("default MaxURLsPerOrigin = %d", c.config.MaxURLsPerOrigin)
	}
	c.enqueue(frontierA + "/1")
	c.enqueue(frontierA + "/2")
	c.enqueue(frontierB + "/1") // Очистка seen.
	if len(c.seen) != 1 {
		t.Fatalf("seen size = %d, want 1", len(c.seen))
	}
	c.enqueue(frontierA + "/1") // URL уже ожидает обработки, несмотря на очистку seen.
	if len(c.seen) != 1 {
		t.Fatal("pending duplicate changed seen")
	}
	assertFrontierOrder(t, c.frontier, frontierA+"/1", frontierB+"/1", frontierA+"/2")
}

// Проверяем Round Robin в настоящем цикле Run, включая добавление
// ссылок из скачанной страницы и порядок RPC-запросов.
func TestRunRoundRobin(t *testing.T) {
	c, client := newRunTestCrawler(t)
	c.config.MaxPages = 6
	var requests []string
	c.httpClient = &http.Client{Transport: runTestTransportFunc(func(req *http.Request) (*http.Response, error) {
		rawURL := req.URL.String()
		requests = append(requests, rawURL)
		body := "<html><body>Page</body></html>"
		if rawURL == frontierA+"/1" {
			body = `<html><body><a href="/2">A2</a><a href="/3">A3</a><a href="https://b.example.test/1">B1</a><a href="https://b.example.test/2">B2</a><a href="https://c.example.test/1">C1</a></body></html>`
		}
		resp := transportTestResponse(req, http.StatusOK, body)
		resp.Header.Set("Content-Type", "text/html")
		return resp, nil
	})}
	c.enqueue(frontierA + "/1")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{frontierA + "/1", frontierA + "/2", frontierB + "/1", frontierC + "/1", frontierA + "/3", frontierB + "/2"}
	assertRunTestURLs(t, client, requests, want, want, want)
	if !slices.Equal(requests, want) || c.frontier.Len() != 0 {
		t.Fatalf("requests = %q, remaining frontier = %d", requests, c.frontier.Len())
	}
}
