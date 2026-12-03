package crawler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Проверяем HTTP-статусы, содержимое и размер страницы.
func TestFetchURLResponse(t *testing.T) {
	const limit = 1024 * 1024

	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{
			name:   "success",
			status: http.StatusOK,
			body:   "<html><body>Hello World</body></html>",
		},
		{
			name:   "empty body",
			status: http.StatusOK,
			body:   "",
		},
		{
			name:    "not found",
			status:  http.StatusNotFound,
			wantErr: "unexpected HTTP status: 404",
		},
		{
			name:    "server error",
			status:  http.StatusInternalServerError,
			wantErr: "unexpected HTTP status: 500",
		},
		{
			name:    "no content",
			status:  http.StatusNoContent,
			wantErr: "unexpected HTTP status: 204",
		},
		{
			name:   "exact size limit",
			status: http.StatusOK,
			body:   strings.Repeat("a", limit),
		},
		{
			name:    "page too large",
			status:  http.StatusOK,
			body:    strings.Repeat("a", limit+1),
			wantErr: "page exceeds maximum size",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Запускаем временный HTTP-сервер.
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet {
						t.Errorf("method = %s, want GET", r.Method)
					}

					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(tt.status)

					if tt.body != "" {
						_, _ = io.WriteString(w, tt.body)
					}
				}),
			)
			defer srv.Close()

			c := &Crawler{
				httpClient: srv.Client(),
			}

			got, err := c.fetchURL(
				context.Background(),
				srv.URL,
			)

			// Если ожидается ошибка, проверяем её.
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}

				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %q, want %q", err.Error(), tt.wantErr)
				}

				return
			}

			// Проверяем отсутствие ошибки.
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			// Проверяем адрес страницы.
			if got.URL != srv.URL {
				t.Fatalf("URL = %q, want %q", got.URL, srv.URL)
			}

			// Проверяем содержимое страницы.
			if string(got.Body) != tt.body {
				t.Fatalf(
					"response body mismatch: got %d bytes, want %d bytes",
					len(got.Body),
					len(tt.body),
				)
			}
		})
	}
}

// Проверяем цепочку HTTP-перенаправлений.
func TestFetchURLRedirect(t *testing.T) {
	const body = `<a href="article.html">Article</a>`

	mux := http.NewServeMux()

	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(
			w,
			r,
			"/intermediate",
			http.StatusMovedPermanently,
		)
	})

	mux.HandleFunc("/intermediate", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(
			w,
			r,
			"/news/index.html",
			http.StatusFound,
		)
	})

	mux.HandleFunc("/news/index.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, body)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := &Crawler{
		httpClient: srv.Client(),
	}

	got, err := c.fetchURL(
		context.Background(),
		srv.URL+"/start",
	)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantURL := srv.URL + "/news/index.html"

	if got.URL != wantURL {
		t.Fatalf("URL = %q, want %q", got.URL, wantURL)
	}

	if string(got.Body) != body {
		t.Fatalf("body = %q, want %q", got.Body, body)
	}
}

// Проверяем некорректный URL.
func TestFetchURLInvalidURL(t *testing.T) {
	c := &Crawler{
		httpClient: &http.Client{},
	}

	_, err := c.fetchURL(
		context.Background(),
		"http://[broken",
	)

	if err == nil {
		t.Fatal("expected an error, got nil")
	}

	if !strings.Contains(err.Error(), "create HTTP request") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Проверяем отменённый контекст.
func TestFetchURLCanceled(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, "Hello")
		}),
	)
	defer srv.Close()

	c := &Crawler{
		httpClient: srv.Client(),
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.fetchURL(ctx, srv.URL)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// Проверяем истечение времени ожидания.
func TestFetchURLDeadline(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = io.WriteString(w, "Slow response")
			}
		}),
	)
	defer srv.Close()

	c := &Crawler{
		httpClient: srv.Client(),
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)
	defer cancel()

	_, err := c.fetchURL(ctx, srv.URL)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}

// Проверяем преждевременное завершение HTTP-ответа.
func TestFetchURLReadError(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Обещаем отправить 100 байт,
			// но отправляем значительно меньше.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, "short body")
		}),
	)
	defer srv.Close()

	c := &Crawler{
		httpClient: srv.Client(),
	}

	_, err := c.fetchURL(context.Background(), srv.URL)

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF, got %v", err)
	}
}
