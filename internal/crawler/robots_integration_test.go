package crawler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
)

// Повторяем конфигурацию из cmd/crawler/main.go: два клиента,
// один транспорт, настоящий RobotsCache. Вместо RateLimitedTransport
// используем транспорт httptest с регистрацией всех попыток HTTP-запросов.
func newRobotsIntegrationCrawler(t *testing.T, srv *httptest.Server) (*Crawler, *fakeGRPCClient, *[]string) {
	t.Helper()
	var requests []string
	base := srv.Client().Transport
	transport := robotsTestTransportFunc(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.String())
		return base.RoundTrip(req)
	})

	serviceClient := &http.Client{Transport: transport}
	cache := NewRobotsCache(serviceClient, "WordCount")
	pageClient := &http.Client{
		Transport:     transport,
		CheckRedirect: RobotsRedirectPolicy(cache),
	}
	client := &fakeGRPCClient{
		acquireResponse: &pb.AcquireURLResponse{
			Status:  pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			LeaseId: "test-lease",
		},
	}
	c := New(Config{CrawlerID: "test-crawler"}, client, pageClient, nil, cache)
	return c, client, &requests
}

func robotsIntegrationServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

// Страховочный таймаут на случай ошибки в политике перенаправлений.
func robotsIntegrationProcess(t *testing.T, c *Crawler, rawURL string) ([]string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.processURL(ctx, rawURL)
}

func assertRobotsIntegrationHTTP(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("HTTP requests = %v, want %v", got, want)
	}
}

func assertRobotsIntegrationRPC(t *testing.T, client *fakeGRPCClient, rawURL string, wantAcquire, wantSubmit int) {
	t.Helper()
	if len(client.acquireRequests) != wantAcquire {
		t.Errorf("AcquireURL calls = %d, want %d", len(client.acquireRequests), wantAcquire)
	}
	if len(client.submitRequests) != wantSubmit {
		t.Errorf("SubmitResult calls = %d, want %d", len(client.submitRequests), wantSubmit)
	}
	for _, req := range client.acquireRequests {
		if req.GetUrl() != rawURL || req.GetCrawlerId() != "test-crawler" {
			t.Errorf("unexpected AcquireURL request: %v", req)
		}
	}
	for _, req := range client.submitRequests {
		if req.GetUrl() != rawURL || req.GetCrawlerId() != "test-crawler" || req.GetLeaseId() != "test-lease" {
			t.Errorf("unexpected SubmitResult request: %v", req)
		}
	}
}

func assertRobotsIntegrationError(t *testing.T, links []string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want error containing %q", err, want)
	}
	if links != nil {
		t.Errorf("links = %v, want nil", links)
	}
}

// Запрещённый исходный URL не должен получать аренду.
func TestProcessURLRobotsDenied(t *testing.T) {
	srv := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /private/\n")
			return
		}
		t.Errorf("unexpected HTTP request: %s", r.URL)
		http.NotFound(w, r)
	})
	c, client, requests := newRobotsIntegrationCrawler(t, srv)
	rawURL := srv.URL + "/private/page"
	links, err := robotsIntegrationProcess(t, c, rawURL)
	if err != nil || links != nil {
		t.Errorf("processURL = (%v, %v), want (nil, nil)", links, err)
	}
	assertRobotsIntegrationHTTP(t, *requests, []string{srv.URL + "/robots.txt"})
	assertRobotsIntegrationRPC(t, client, rawURL, 0, 0)
}

// Ошибка получения правил запрещает обработку до получения аренды.
func TestProcessURLRobotsError(t *testing.T) {
	srv := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/robots.txt" {
			t.Errorf("unexpected HTTP request: %s", r.URL)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c, client, requests := newRobotsIntegrationCrawler(t, srv)
	// Второй URL тоже должен быть отклонён, но уже без HTTP-запроса.
	for _, path := range []string{"/page1", "/page2"} {
		rawURL := srv.URL + path
		links, err := robotsIntegrationProcess(t, c, rawURL)
		assertRobotsIntegrationError(t, links, err, "check robots.txt:")
		assertRobotsIntegrationRPC(t, client, rawURL, 0, 0)
	}
	assertRobotsIntegrationHTTP(t, *requests, []string{srv.URL + "/robots.txt"})
}

// Разрешённая цепочка редиректов: проверяем конечный URL для ссылок,
// исходный URL для аренды/результата и подсчёт слов.
func TestRobotsRedirectAllowed(t *testing.T) {
	srv := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /private/\nAllow: /private/public/\n")
		case "/start":
			http.Redirect(w, r, "/middle", http.StatusMovedPermanently)
		case "/middle":
			http.Redirect(w, r, "/private/public/index.html", http.StatusFound)
		case "/private/public/index.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<html><body>apple apple <a href="next.html">banana</a></body></html>`)
		default:
			t.Errorf("unexpected HTTP request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	c, client, requests := newRobotsIntegrationCrawler(t, srv)
	rawURL := srv.URL + "/start"
	links, err := robotsIntegrationProcess(t, c, rawURL)
	if err != nil {
		t.Fatalf("processURL: %v", err)
	}
	if want := []string{srv.URL + "/private/public/next.html"}; !slices.Equal(links, want) {
		t.Errorf("links = %v, want %v", links, want)
	}
	assertRobotsIntegrationHTTP(t, *requests, []string{
		srv.URL + "/robots.txt", rawURL, srv.URL + "/middle", srv.URL + "/private/public/index.html",
	})
	assertRobotsIntegrationRPC(t, client, rawURL, 1, 1)
	if len(client.submitRequests) == 1 {
		want := map[string]int64{"apple": 2, "banana": 1}
		if got := client.submitRequests[0].GetWordCounts(); !reflect.DeepEqual(got, want) {
			t.Errorf("word counts = %v, want %v", got, want)
		}
	}
}

// Проверяем запрет не только первого, но и последующих редиректов.
func TestRobotsRedirectDenied(t *testing.T) {
	srv := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /private/\n")
		case "/start":
			http.Redirect(w, r, "/middle", http.StatusFound)
		case "/middle":
			http.Redirect(w, r, "/private/page", http.StatusFound)
		default:
			t.Errorf("forbidden or unexpected HTTP request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	c, client, requests := newRobotsIntegrationCrawler(t, srv)
	rawURL := srv.URL + "/start"
	links, err := robotsIntegrationProcess(t, c, rawURL)
	assertRobotsIntegrationError(t, links, err, "robots.txt disallows redirect")
	assertRobotsIntegrationHTTP(t, *requests, []string{srv.URL + "/robots.txt", rawURL, srv.URL + "/middle"})
	// Аренда исходного URL уже получена, но результат не отправляется.
	assertRobotsIntegrationRPC(t, client, rawURL, 1, 0)
}

// Два локальных сервера с разными портами — два разных origin.
// Правила исходного origin не должны применяться к новому origin.
func TestRobotsRedirectCrossOrigin(t *testing.T) {
	for _, tt := range []struct {
		name         string
		sourceRules  string
		targetRules  string
		targetStatus int
		wantErr      string
	}{
		{"allowed", "Disallow: /target\n", "Disallow: /private/\n", http.StatusOK, ""},
		{"denied", "Disallow: /private/\n", "Disallow: /target\n", http.StatusOK, "robots.txt disallows redirect"},
		{"robots unavailable", "Disallow: /private/\n", "", http.StatusServiceUnavailable, "check redirect robots.txt:"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			target := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/robots.txt":
					w.WriteHeader(tt.targetStatus)
					if tt.targetStatus == http.StatusOK {
						_, _ = io.WriteString(w, "User-agent: *\n"+tt.targetRules)
					}
				case "/target":
					if tt.wantErr != "" {
						t.Error("forbidden target was requested")
					}
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = io.WriteString(w, `<html><body><a href="/next">Next</a></body></html>`)
				default:
					t.Errorf("unexpected target request: %s", r.URL)
					http.NotFound(w, r)
				}
			})
			source := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/robots.txt":
					_, _ = io.WriteString(w, "User-agent: *\n"+tt.sourceRules)
				case "/start":
					http.Redirect(w, r, target.URL+"/target", http.StatusFound)
				default:
					t.Errorf("unexpected source request: %s", r.URL)
					http.NotFound(w, r)
				}
			})
			c, client, requests := newRobotsIntegrationCrawler(t, source)
			rawURL := source.URL + "/start"
			links, err := robotsIntegrationProcess(t, c, rawURL)
			wantHTTP := []string{source.URL + "/robots.txt", rawURL, target.URL + "/robots.txt"}
			wantSubmit := 0
			if tt.wantErr != "" {
				assertRobotsIntegrationError(t, links, err, tt.wantErr)
			} else {
				if err != nil {
					t.Fatalf("processURL: %v", err)
				}
				if want := []string{target.URL + "/next"}; !slices.Equal(links, want) {
					t.Errorf("links = %v, want %v", links, want)
				}
				wantHTTP = append(wantHTTP, target.URL+"/target")
				wantSubmit = 1
			}
			assertRobotsIntegrationHTTP(t, *requests, wantHTTP)
			assertRobotsIntegrationRPC(t, client, rawURL, 1, wantSubmit)
		})
	}
}

// Ограничение относится к количеству запросов страниц, а не к robots.txt.
func TestRobotsRedirectLimit(t *testing.T) {
	srv := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			t.Errorf("unexpected HTTP request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	c, client, requests := newRobotsIntegrationCrawler(t, srv)
	rawURL := srv.URL + "/loop"
	links, err := robotsIntegrationProcess(t, c, rawURL)
	assertRobotsIntegrationError(t, links, err, "too many HTTP redirects")
	wantHTTP := []string{srv.URL + "/robots.txt"}
	for i := 0; i < maxRedirectRequests; i++ {
		wantHTTP = append(wantHTTP, rawURL)
	}
	assertRobotsIntegrationHTTP(t, *requests, wantHTTP)
	assertRobotsIntegrationRPC(t, client, rawURL, 1, 0)
}

// Перенаправление файла правил не проходит через RobotsRedirectPolicy.
// Загруженные правила кешируются для исходного origin и реально работают.
func TestRobotsFileRedirect(t *testing.T) {
	srv := robotsIntegrationServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.Redirect(w, r, "/rules.txt", http.StatusFound)
		case "/rules.txt":
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /private/\nDisallow: /rules.txt\n")
		case "/public":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<html><body>apple</body></html>`)
		default:
			t.Errorf("forbidden or unexpected HTTP request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	c, client, requests := newRobotsIntegrationCrawler(t, srv)
	denied := srv.URL + "/private/page"
	links, err := robotsIntegrationProcess(t, c, denied)
	if err != nil || links != nil {
		t.Fatalf("denied processURL = (%v, %v), want (nil, nil)", links, err)
	}
	assertRobotsIntegrationRPC(t, client, denied, 0, 0)
	assertRobotsIntegrationHTTP(t, *requests, []string{srv.URL + "/robots.txt", srv.URL + "/rules.txt"})

	allowed := srv.URL + "/public"
	links, err = robotsIntegrationProcess(t, c, allowed)
	if err != nil || len(links) != 0 {
		t.Fatalf("allowed processURL = (%v, %v), want no links and no error", links, err)
	}
	assertRobotsIntegrationHTTP(t, *requests, []string{srv.URL + "/robots.txt", srv.URL + "/rules.txt", allowed})
	assertRobotsIntegrationRPC(t, client, allowed, 1, 1)
}
