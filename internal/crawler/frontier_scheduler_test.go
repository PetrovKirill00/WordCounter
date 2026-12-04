package crawler

import (
	"testing"
	"time"
)

func TestFrontierPopReady(t *testing.T) {
	f := newFrontier(10, 4)
	a, b, c := frontierA, frontierB, frontierC
	for _, u := range []string{a + "/1", a + "/2", b + "/1", b + "/2", c + "/1"} {
		if !f.Push(u) {
			t.Fatalf("Push rejected %s", u)
		}
	}
	delay := 4 * time.Minute
	state := func(origin string) (time.Duration, bool) {
		switch origin {
		case a:
			return 0, true
		case b:
			return delay, false
		default:
			return 0, false
		}
	}
	if u, ok, w := f.PopReady(state); u != c+"/1" || !ok || w != 0 {
		t.Fatalf("PopReady = %q, %v, %v", u, ok, w)
	}
	if f.Len() != 2 || len(f.pending) != 2 || len(f.queues) != 1 || len(f.origins) != 1 {
		t.Fatalf("unexpected frontier after discard: %+v", f)
	}
	if _, ok := f.pending[a+"/1"]; ok {
		t.Fatal("blocked URL remained pending")
	}
	if u, ok, w := f.PopReady(state); u != "" || ok || w != delay {
		t.Fatalf("deferred PopReady = %q, %v, %v", u, ok, w)
	}
	if f.Len() != 2 {
		t.Fatal("deferred URL was lost")
	}
	delay = 0
	for _, want := range []string{b + "/1", b + "/2"} {
		if u, ok, w := f.PopReady(state); u != want || !ok || w != 0 {
			t.Fatalf("PopReady = %q, %v, %v, want %q", u, ok, w, want)
		}
	}
	if u, ok, w := f.PopReady(state); u != "" || ok || w != 0 {
		t.Fatalf("empty PopReady = %q, %v, %v", u, ok, w)
	}
}

func TestFrontierPopReadyEarliestWait(t *testing.T) {
	f := newFrontier(10, 4)
	f.Push(frontierA + "/1")
	f.Push(frontierB + "/1")
	f.Push(frontierC + "/1")
	if _, ok, w := f.PopReady(func(origin string) (time.Duration, bool) {
		switch origin {
		case frontierA:
			return time.Minute, false
		case frontierB:
			return 0, true
		default:
			return 10 * time.Second, false
		}
	}); ok || w != 10*time.Second {
		t.Fatalf("ok=%v wait=%v", ok, w)
	}
	assertFrontierOrder(t, f, frontierA+"/1", frontierC+"/1")
}
