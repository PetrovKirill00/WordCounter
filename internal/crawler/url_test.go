package crawler

import (
	"net/url"
	"testing"
)

func TestNormalizeURL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "lowercase scheme",
			input: "HTTPS://example.com/",
			want:  "https://example.com/",
		},
		{
			name:  "lowercase hostname",
			input: "https://EXAMPLE.COM/",
			want:  "https://example.com/",
		},
		{
			name:  "empty path",
			input: "https://example.com",
			want:  "https://example.com/",
		},
		{
			name:  "default HTTP port",
			input: "http://example.com:80/",
			want:  "http://example.com/",
		},
		{
			name:  "default HTTPS port",
			input: "https://example.com:443/",
			want:  "https://example.com/",
		},
		{
			name:  "non-default port",
			input: "http://example.com:8080/",
			want:  "http://example.com:8080/",
		},
		{
			name:  "HTTP with port 443",
			input: "http://example.com:443/",
			want:  "http://example.com:443/",
		},
		{
			name:  "HTTPS with port 80",
			input: "https://example.com:80/",
			want:  "https://example.com:80/",
		},
		{
			name:  "remove fragment",
			input: "https://example.com/news#top",
			want:  "https://example.com/news",
		},
		{
			name:  "remove encoded fragment",
			input: "https://example.com/news#a%2Fb",
			want:  "https://example.com/news",
		},
		{
			name:  "preserve path case",
			input: "https://example.com/News/Article",
			want:  "https://example.com/News/Article",
		},
		{
			name:  "preserve trailing slash",
			input: "https://example.com/news/",
			want:  "https://example.com/news/",
		},
		{
			name:  "preserve query",
			input: "https://example.com/?id=5",
			want:  "https://example.com/?id=5",
		},
		{
			name:  "preserve query order",
			input: "https://example.com/?b=2&a=1",
			want:  "https://example.com/?b=2&a=1",
		},
		{
			name:  "preserve escaped path",
			input: "https://example.com/a%2Fb",
			want:  "https://example.com/a%2Fb",
		},
		{
			name:  "IPv4",
			input: "http://192.0.2.1:80",
			want:  "http://192.0.2.1/",
		},
		{
			name:  "IPv6 without port",
			input: "https://[2001:db8::1]",
			want:  "https://[2001:db8::1]/",
		},
		{
			name:  "IPv6 default port",
			input: "https://[2001:db8::1]:443/",
			want:  "https://[2001:db8::1]/",
		},
		{
			name:  "IPv6 non-default port",
			input: "https://[2001:db8::1]:8080/",
			want:  "https://[2001:db8::1]:8080/",
		},
		{
			name:  "combined normalization",
			input: "HTTPS://EXAMPLE.COM:443/News?id=5#top",
			want:  "https://example.com/News?id=5",
		},
		{
			name:  "already normalized",
			input: "https://example.com/news",
			want:  "https://example.com/news",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.input)
			if err != nil {
				t.Fatalf("failed to parse URL: %v", err)
			}

			got := normalizeURL(u)

			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeURLDoesNotMutate(t *testing.T) {
	u, err := url.Parse("https://EXAMPLE.COM:443#top")
	if err != nil {
		t.Fatal(err)
	}

	before := *u

	normalizeURL(u)

	if *u != before {
		t.Fatalf(
			"original URL was modified: got %+v, want %+v",
			*u, before,
		)
	}
}

func TestNormalizeURLIdempotent(t *testing.T) {
	u, err := url.Parse("HTTPS://EXAMPLE.COM:443#top")
	if err != nil {
		t.Fatal(err)
	}

	first := normalizeURL(u)

	normalized, err := url.Parse(first)
	if err != nil {
		t.Fatal(err)
	}

	second := normalizeURL(normalized)

	if first != second {
		t.Fatalf("first = %q, second = %q", first, second)
	}
}
