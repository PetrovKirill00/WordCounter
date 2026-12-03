package crawler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Проверяем выбор группы, Allow/Disallow и передачу query-параметров.
// Один robots.txt должен обслуживать все URL одного origin.
func TestRobotsAllowed(t *testing.T) {
	const body = `
User-agent: *
Disallow: /fallback/

User-agent: WordCount
Disallow: /private/
Allow: /private/public/
Disallow: /w/
Allow: /w/api.php?action=mobileview&
Disallow: /wiki/Special%3A
Crawl-delay: 15
`
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/robots.txt" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	cache := NewRobotsCache(srv.Client(), "WordCount")
	ctx := context.Background()
	for _, tt := range []struct {
		path string
		want bool
	}{
		{"/wiki/Go", true},
		{"/private/data", false},
		{"/private/public/info", true},
		{"/fallback/data", true}, // Именованная группа не наследует *.
		{"/w/api.php?action=query", false},
		{"/w/api.php?action=mobileview&page=Go", true},
		{"/wiki/Special%3ARandom", false},
		{"/private/data#top", false},
	} {
		t.Run(tt.path, func(t *testing.T) {
			got, err := cache.Allowed(ctx, srv.URL+tt.path)
			if err != nil || got != tt.want {
				t.Fatalf("Allowed = (%v, %v), want (%v, nil)", got, err, tt.want)
			}
		})
	}
	group, err := cache.getGroup(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if group.CrawlDelay != 15*time.Second {
		t.Errorf("CrawlDelay = %v, want 15s", group.CrawlDelay)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("robots requests = %d, want 1", got)
	}

	// Для неизвестного робота используется группа по умолчанию.
	other := NewRobotsCache(srv.Client(), "OtherBot")
	allowed, err := other.Allowed(ctx, srv.URL+"/fallback/data")
	if err != nil || allowed {
		t.Fatalf("fallback Allowed = (%v, %v), want (false, nil)", allowed, err)
	}
}

// Правила разных origin не смешиваются. Просроченная запись обновляется
// при следующем обращении, а не по фоновому таймеру.
func TestRobotsCacheRefresh(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /private/\n")
			return
		}
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
	}))
	defer srv.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer other.Close()

	cache := NewRobotsCache(srv.Client(), "WordCount")
	ctx := context.Background()
	before := time.Now()
	allowed, err := cache.Allowed(ctx, srv.URL+"/article")
	if err != nil || !allowed {
		t.Fatalf("initial Allowed = (%v, %v), want (true, nil)", allowed, err)
	}
	entry, ok := cache.entries[srv.URL]
	if !ok || entry.group == nil || entry.loadErr != nil {
		t.Fatalf("invalid cached entry: %+v", entry)
	}
	if entry.expiresAt.Before(before.Add(robotsCacheTTL)) ||
		entry.expiresAt.After(time.Now().Add(robotsCacheTTL)) {
		t.Errorf("unexpected expiration: %v", entry.expiresAt)
	}

	// Искусственно делаем запись просроченной: не ждём 24 часа.
	entry.expiresAt = time.Now().Add(-time.Second)
	cache.entries[srv.URL] = entry
	allowed, err = cache.Allowed(ctx, srv.URL+"/article")
	if err != nil || allowed {
		t.Fatalf("refreshed Allowed = (%v, %v), want (false, nil)", allowed, err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("robots requests = %d, want 2", got)
	}
	if !cache.entries[srv.URL].expiresAt.After(time.Now()) {
		t.Error("refreshed entry is expired")
	}

	// Другой порт означает другой origin. Его 404 разрешает обход.
	allowed, err = cache.Allowed(ctx, other.URL+"/article")
	if err != nil || !allowed {
		t.Fatalf("other origin Allowed = (%v, %v), want (true, nil)", allowed, err)
	}
	if len(cache.entries) != 2 {
		t.Errorf("cached origins = %d, want 2", len(cache.entries))
	}
}

// HTTP-ошибки запрещают обход и кешируются. После истечения запрета
// успешная загрузка должна заменить ошибку правилами.
func TestRobotsNegativeCache(t *testing.T) {
	for _, tt := range []struct {
		name       string
		status     int
		retryAfter string
		minTTL     time.Duration
	}{
		{"unauthorized", http.StatusUnauthorized, "", robotsErrorTTL},
		{"forbidden", http.StatusForbidden, "", robotsErrorTTL},
		{"rate limited", http.StatusTooManyRequests, "600", 10 * time.Minute},
		{"unavailable", http.StatusServiceUnavailable, "", robotsErrorTTL},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					if tt.retryAfter != "" {
						w.Header().Set("Retry-After", tt.retryAfter)
					}
					w.WriteHeader(tt.status)
					return
				}
				w.WriteHeader(http.StatusNotFound)
			}))
			defer srv.Close()

			cache := NewRobotsCache(srv.Client(), "WordCount")
			ctx := context.Background()
			before := time.Now()
			allowed, firstErr := cache.Allowed(ctx, srv.URL+"/a")
			if allowed || firstErr == nil {
				t.Fatalf("Allowed = (%v, %v), want (false, error)", allowed, firstErr)
			}
			entry, ok := cache.entries[srv.URL]
			if !ok || entry.group != nil || entry.loadErr == nil {
				t.Fatalf("invalid negative cache entry: %+v", entry)
			}
			if entry.expiresAt.Before(before.Add(tt.minTTL)) {
				t.Errorf("negative cache expires too early: %v", entry.expiresAt)
			}
			allowed, err := cache.Allowed(ctx, srv.URL+"/b")
			if allowed || err == nil || !errors.Is(err, firstErr) {
				t.Fatalf("cached Allowed = (%v, %v), want (false, original error)", allowed, err)
			}
			if got := calls.Load(); got != 1 {
				t.Fatalf("robots requests during negative TTL = %d, want 1", got)
			}

			entry.expiresAt = time.Now().Add(-time.Second)
			cache.entries[srv.URL] = entry
			allowed, err = cache.Allowed(ctx, srv.URL+"/c")
			if err != nil || !allowed {
				t.Fatalf("recovered Allowed = (%v, %v), want (true, nil)", allowed, err)
			}
			if got := calls.Load(); got != 2 {
				t.Errorf("robots requests after expiry = %d, want 2", got)
			}
			if got := cache.entries[srv.URL]; got.group == nil || got.loadErr != nil {
				t.Errorf("error entry not replaced: %+v", got)
			}
		})
	}
}

func TestRetryAfterAt(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name  string
		value string
		want  time.Time
	}{
		{"missing", "", now.Add(robotsErrorTTL)},
		{"invalid", "invalid", now.Add(robotsErrorTTL)},
		{"negative", "-1", now.Add(robotsErrorTTL)},
		{"short delay", "60", now.Add(robotsErrorTTL)},
		{"long delay", "600", now.Add(10 * time.Minute)},
		{"HTTP date", now.Add(time.Hour).Format(http.TimeFormat), now.Add(time.Hour)},
		{"past HTTP date", now.Add(-time.Hour).Format(http.TimeFormat), now.Add(robotsErrorTTL)},
		{"duration overflow", "18446744073709551615", now.Add(time.Duration(1<<63 - 1))},
		{"uint64 overflow", "18446744073709551616", now.Add(time.Duration(1<<63 - 1))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := retryAfterAt(now, tt.value, robotsErrorTTL); !got.Equal(tt.want) {
				t.Errorf("retry at = %v, want %v", got, tt.want)
			}
		})
	}
}

// Слишком большой файл нельзя считать корректно загруженным.
func TestRobotsTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("\n", robotsMaxSize+1))
	}))
	defer srv.Close()
	cache := NewRobotsCache(srv.Client(), "WordCount")
	allowed, err := cache.Allowed(context.Background(), srv.URL+"/article")
	if allowed || err == nil || !strings.Contains(err.Error(), "maximum size") {
		t.Fatalf("Allowed = (%v, %v), want size limit error", allowed, err)
	}
}

// Адаптер для детерминированной отмены запроса без гонки с HTTP-ответом.
type robotsTestTransportFunc func(*http.Request) (*http.Response, error)

func (f robotsTestTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Отмена родительского контекста во время загрузки не должна создавать
// отрицательную запись для исправного сайта.
func TestRobotsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const origin = "https://robots.example.test"
	calls := 0
	client := &http.Client{Transport: robotsTestTransportFunc(
		func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				cancel()
				return nil, req.Context().Err()
			}
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    req,
			}, nil
		},
	)}
	cache := NewRobotsCache(client, "WordCount")
	allowed, err := cache.Allowed(ctx, origin+"/article")
	if allowed || !errors.Is(err, context.Canceled) {
		t.Fatalf("Allowed = (%v, %v), want (false, context.Canceled)", allowed, err)
	}
	if len(cache.entries) != 0 {
		t.Fatal("canceled request was cached")
	}
	allowed, err = cache.Allowed(context.Background(), origin+"/article")
	if err != nil || !allowed {
		t.Fatalf("new request = (%v, %v), want (true, nil)", allowed, err)
	}
	if calls != 2 {
		t.Errorf("robots requests = %d, want 2", calls)
	}
}

func TestRobotsInvalidURL(t *testing.T) {
	// Клиент не нужен: все эти URL должны отклоняться до HTTP-запроса.
	cache := NewRobotsCache(nil, "WordCount")
	for _, rawURL := range []string{"", "/relative", "ftp://example.com/a", "https://", "http://[broken"} {
		t.Run(rawURL, func(t *testing.T) {
			allowed, err := cache.Allowed(context.Background(), rawURL)
			if allowed || err == nil {
				t.Errorf("Allowed(%q) = (%v, %v), want (false, error)", rawURL, allowed, err)
			}
		})
	}
	if len(cache.entries) != 0 {
		t.Error("invalid URLs were cached")
	}
}
