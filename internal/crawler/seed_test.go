package crawler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const wikipediaEndpoint = "https://en.wikipedia.org/w/api.php"

const testUserAgent = "kosyanip@gmail.com https://github.com/PetrovKirill00/WordCounter"

// Проверяем получение случайной статьи
// от настоящего API Википедии.
func TestNextSeedSuccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Wikipedia integration test")
	}

	provider := NewWikipediaSeedProvider(
		&http.Client{},
		wikipediaEndpoint,
		testUserAgent,
	)

	seed, err := provider.NextSeed(context.Background())
	if err != nil {
		t.Fatalf("NextSeed failed: %v", err)
	}

	// Проверяем, что получили непустой URL.
	if seed == "" {
		t.Fatal("received empty seed URL")
	}

	// Проверяем корректность URL.
	u, err := url.Parse(seed)
	if err != nil {
		t.Fatalf("invalid seed URL: %v", err)
	}

	// Проверяем протокол.
	if u.Scheme != "https" {
		t.Errorf("unexpected scheme: %q", u.Scheme)
	}

	// Проверяем принадлежность Википедии.
	if u.Hostname() != "en.wikipedia.org" {
		t.Errorf("unexpected hostname: %q", u.Hostname())
	}

	// Проверяем, что получили адрес страницы.
	if !strings.HasPrefix(u.Path, "/wiki/") {
		t.Errorf("unexpected article path: %q", u.Path)
	}

	// Проверяем отсутствие фрагмента.
	if u.Fragment != "" {
		t.Errorf("unexpected fragment: %q", u.Fragment)
	}

	t.Logf("received seed URL: %s", seed)
}

// Проверяем обработку отменённого контекста.
func TestNextSeedCanceledContext(t *testing.T) {
	provider := NewWikipediaSeedProvider(
		&http.Client{},
		wikipediaEndpoint,
		testUserAgent,
	)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	seed, err := provider.NextSeed(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if seed != "" {
		t.Errorf("expected empty seed, got %q", seed)
	}
}

// Проверяем обработку некорректного endpoint.
func TestNextSeedInvalidEndpoint(t *testing.T) {
	provider := NewWikipediaSeedProvider(
		&http.Client{},
		"://invalid-url",
		testUserAgent,
	)

	seed, err := provider.NextSeed(context.Background())

	if err == nil {
		t.Fatal("expected an error")
	}

	if seed != "" {
		t.Errorf("expected empty seed, got %q", seed)
	}
}
