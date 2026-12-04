package crawler

import (
	"slices"
	"testing"
)

const (
	frontierA = "https://a.example.test"
	frontierB = "https://b.example.test"
	frontierC = "https://c.example.test"
)

func pushFrontierURLs(t *testing.T, f *Frontier, urls ...string) {
	t.Helper()
	for _, rawURL := range urls {
		if !f.Push(rawURL) {
			t.Fatalf("Push(%q) unexpectedly rejected", rawURL)
		}
	}
}

func assertFrontierOrder(t *testing.T, f *Frontier, want ...string) {
	t.Helper()
	if f.Len() != len(want) {
		t.Fatalf("frontier size = %d, want %d", f.Len(), len(want))
	}
	var got []string
	for range want {
		rawURL, ok := f.Pop()
		if !ok {
			t.Fatal("unexpected empty frontier")
		}
		got = append(got, rawURL)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("pop order = %q, want %q", got, want)
	}
	if rawURL, ok := f.Pop(); rawURL != "" || ok {
		t.Fatalf("empty Pop = (%q, %v)", rawURL, ok)
	}
	if f.Len() != 0 || len(f.queues) != 0 || len(f.origins) != 0 || len(f.pending) != 0 {
		t.Fatalf("frontier retains entries after drain: %+v", f)
	}
}

func TestFrontierRoundRobin(t *testing.T) {
	f := newFrontier(10, 5)
	pushFrontierURLs(t, f,
		frontierA+"/1", frontierA+"/2", frontierA+"/3",
		frontierB+"/1", frontierB+"/2", frontierC+"/1",
	)
	assertFrontierOrder(t, f,
		frontierA+"/1", frontierB+"/1", frontierC+"/1",
		frontierA+"/2", frontierB+"/2", frontierA+"/3",
	)
}

func TestFrontierReplenish(t *testing.T) {
	f := newFrontier(10, 5)
	pushFrontierURLs(t, f, frontierA+"/1", frontierB+"/1", frontierB+"/2")
	if got, ok := f.Pop(); !ok || got != frontierA+"/1" {
		t.Fatalf("first Pop = (%q, %v)", got, ok)
	}
	// A уже не находится в списке origin. Новые ссылки ставят его в конец.
	pushFrontierURLs(t, f, frontierA+"/2", frontierB+"/3", frontierC+"/1")
	assertFrontierOrder(t, f, frontierB+"/1", frontierA+"/2", frontierC+"/1", frontierB+"/2", frontierB+"/3")
	// После полного опустошения frontier можно снова использовать.
	pushFrontierURLs(t, f, frontierA+"/3")
	assertFrontierOrder(t, f, frontierA+"/3")
}

func TestFrontierLimits(t *testing.T) {
	f := newFrontier(3, 2)
	pushFrontierURLs(t, f, frontierA+"/1", frontierA+"/2")
	if f.Push(frontierA + "/3") {
		t.Fatal("per-origin limit exceeded")
	}
	pushFrontierURLs(t, f, frontierB+"/1")
	if f.Push(frontierC + "/1") {
		t.Fatal("global limit exceeded")
	}
	if f.Len() != 3 {
		t.Fatalf("frontier size = %d, want 3", f.Len())
	}
	if got, ok := f.Pop(); !ok || got != frontierA+"/1" {
		t.Fatalf("first Pop = (%q, %v)", got, ok)
	}
	pushFrontierURLs(t, f, frontierA+"/3")
	assertFrontierOrder(t, f, frontierB+"/1", frontierA+"/2", frontierA+"/3")
}

func TestFrontierDuplicatesAndInvalidURLs(t *testing.T) {
	f := newFrontier(10, 5)
	pushFrontierURLs(t, f, frontierA+"/1")
	for _, rawURL := range []string{frontierA + "/1", "", "/relative", "ftp://example.test/a", "https://[broken"} {
		if f.Push(rawURL) {
			t.Fatalf("unexpected acceptance of %q", rawURL)
		}
	}
	assertFrontierOrder(t, f, frontierA+"/1")
}

func TestFrontierOriginIncludesSchemeAndPort(t *testing.T) {
	f := newFrontier(3, 1)
	pushFrontierURLs(t, f, "https://example.test/1", "http://example.test/1", "https://example.test:8443/1")
	assertFrontierOrder(t, f, "https://example.test/1", "http://example.test/1", "https://example.test:8443/1")
}
