package crawler

import (
	"slices"
	"testing"
)

func newTestCrawler(maxFrontier int) *Crawler {
	return New(
		Config{
			MaxFrontier: maxFrontier,
			MaxSeen:     100,
		},
		nil,
		nil,
		nil,
		nil,
	)
}

// Проверка порядка LIFO
func TestFrontierLIFO(t *testing.T) {
	c := newTestCrawler(3)

	c.enqueue("A")
	c.enqueue("B")
	c.enqueue("C")

	url, ok := c.popNewest()
	if url != "C" || !ok {
		t.Fatalf("first pop expected %q got %q", "C", url)
	}
	url, ok = c.popNewest()
	if url != "B" || !ok {
		t.Fatalf("second pop expected %q got %q", "B", url)
	}
	url, ok = c.popNewest()
	if url != "A" || !ok {
		t.Fatalf("third pop expected %q got %q", "A", url)
	}
	url, ok = c.popNewest()
	if url != "" || ok {
		t.Fatalf("last pop expected %q got %q", "", url)
	}
}

func TestFrontierOverflow(t *testing.T) {
	c := newTestCrawler(3)

	c.enqueue("A")
	c.enqueue("B")
	c.enqueue("C")
	c.enqueue("D")

	if len(c.frontier) != 3 {
		t.Fatalf("length error expected 3 got %d", len(c.frontier))
	}

	// Проверяем, что удалился именно A
	foundA := false
	for _, s := range c.frontier {
		if s == "A" {
			foundA = true
		}
	}
	if foundA {
		t.Fatal("A was not removed")
	}

	got := make([]string, 0)
	for range 3 {
		elem, _ := c.popNewest()
		got = append(got, elem)
	}
	want := []string{"D", "C", "B"}
	if !slices.Equal(got, want) {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if len(c.frontier) != 0 {
		t.Fatal("frontier is not empty")
	}
}

// Проверка защиты от дубликатов
// Проверка защиты от дубликатов.
func TestFrontierDuplicates(t *testing.T) {
	c := newTestCrawler(3)

	c.enqueue("A")
	c.enqueue("A")
	c.enqueue("B")
	c.enqueue("A")

	if len(c.frontier) != 2 {
		t.Fatalf("frontier length = %d, want 2", len(c.frontier))
	}

	expected := []string{"B", "A"}

	for i, want := range expected {
		got, ok := c.popNewest()

		if got != want || !ok {
			t.Fatalf(
				"pop #%d: got (%q, %v), want (%q, true)",
				i+1, got, ok, want,
			)
		}
	}

	got, ok := c.popNewest()

	if got != "" || ok {
		t.Fatalf("expected empty frontier, got (%q, %v)", got, ok)
	}
}

// Проверка очистки seen при достижении MaxSeen.
func TestFrontierSeenReset(t *testing.T) {
	c := newTestCrawler(10)
	c.config.MaxSeen = 3

	c.enqueue("A")
	c.enqueue("B")
	c.enqueue("C")

	// Проверяем размер seen до очистки.
	if len(c.seen) != 3 {
		t.Fatalf("seen length: expected 3, got %d", len(c.seen))
	}

	c.enqueue("D")

	// Проверяем размер seen после очистки.
	if len(c.seen) != 1 {
		t.Fatalf("seen length: expected 1, got %d", len(c.seen))
	}

	// Проверяем наличие нового URL.
	if _, ok := c.seen["D"]; !ok {
		t.Fatal("D is missing from seen")
	}

	// Проверяем отсутствие старых URL.
	for _, url := range []string{"A", "B", "C"} {
		if _, ok := c.seen[url]; ok {
			t.Fatalf("%q was not removed from seen", url)
		}
	}

	// Проверяем, что frontier остался неизменным
	// за исключением добавления нового URL.
	want := []string{"A", "B", "C", "D"}

	if !slices.Equal(c.frontier, want) {
		t.Fatalf("frontier: expected %q, got %q", want, c.frontier)
	}
}
