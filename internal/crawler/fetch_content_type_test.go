package crawler

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Транспорт без сети: сервер не добавляет Content-Type автоматически.
type fetchContentTypeTransportFunc func(*http.Request) (*http.Response, error)

func (f fetchContentTypeTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Проверяем не только ошибку, но и отсутствие чтения отвергнутого тела.
type fetchContentTypeBody struct {
	io.Reader
	reads  int
	closed bool
}

func (b *fetchContentTypeBody) Read(p []byte) (int, error) {
	b.reads++
	return b.Reader.Read(p)
}

func (b *fetchContentTypeBody) Close() error {
	b.closed = true
	return nil
}

func TestFetchURLContentType(t *testing.T) {
	const rawURL = "https://example.test/page"
	const html = "<html><body>Hello</body></html>"

	for _, tt := range []struct {
		name        string
		contentType string
		wantErr     string
	}{
		{"html", "text/html", ""},
		{"charset", "text/html; charset=utf-8", ""},
		{"uppercase", "TEXT/HTML", ""},
		{"quoted charset", `text/html; charset="utf-8"`, ""},
		{"plain text", "text/plain", "unsupported Content-Type"},
		{"pdf", "application/pdf", "unsupported Content-Type"},
		{"image", "image/png", "unsupported Content-Type"},
		{"json", "application/json", "unsupported Content-Type"},
		{"archive", "application/zip", "unsupported Content-Type"},
		{"xhtml", "application/xhtml+xml", "unsupported Content-Type"},
		{"missing", "", "parse Content-Type"},
		{"malformed", "text/html; charset=", "parse Content-Type"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := &fetchContentTypeBody{Reader: strings.NewReader(html)}
			header := make(http.Header)
			if tt.contentType != "" {
				header.Set("Content-Type", tt.contentType)
			}
			c := &Crawler{httpClient: &http.Client{
				Transport: fetchContentTypeTransportFunc(func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     header,
						Body:       body,
						Request:    req,
					}, nil
				}),
			}}

			page, err := c.fetchURL(context.Background(), rawURL)
			if !body.closed {
				t.Error("response body was not closed")
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				if body.reads != 0 {
					t.Errorf("rejected response body was read %d times", body.reads)
				}
				if page.URL != "" || page.Body != nil {
					t.Errorf("rejected response returned a page: %+v", page)
				}
				return
			}

			if err != nil {
				t.Fatalf("fetchURL: %v", err)
			}
			if page.URL != rawURL || string(page.Body) != html {
				t.Errorf("unexpected fetched page: %+v", page)
			}
			if body.reads == 0 {
				t.Error("HTML response body was not read")
			}
		})
	}
}
