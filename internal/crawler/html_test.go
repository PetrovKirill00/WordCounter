package crawler

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestExtractLinks(t *testing.T) {
	tests := []struct {
		name    string
		pageURL string
		body    string
		want    []string
		wantErr bool
	}{
		{
			name:    "absolute links",
			pageURL: "https://example.com/",
			body: `
				<a href="https://go.dev/">Go</a>
				<a href="http://example.org/">Example</a>
			`,
			want: []string{
				"https://go.dev/",
				"http://example.org/",
			},
		},
		{
			name:    "relative links",
			pageURL: "https://example.com/news/index.html",
			body: `
				<a href="/about">About</a>
				<a href="article.html">Article</a>
				<a href="../contacts">Contacts</a>
			`,
			want: []string{
				"https://example.com/about",
				"https://example.com/news/article.html",
				"https://example.com/contacts",
			},
		},
		{
			name:    "protocol relative links",
			pageURL: "https://example.com/",
			body: `
				<a href="//go.dev/doc/">Documentation</a>
			`,
			want: []string{
				"https://go.dev/doc/",
			},
		},
		{
			name:    "duplicate links",
			pageURL: "https://example.com/",
			body: `
				<a href="/news">News</a>
				<a href="/news">News again</a>
				<a href="/about">About</a>
				<a href="/news">News again</a>
			`,
			want: []string{
				"https://example.com/news",
				"https://example.com/about",
			},
		},
		{
			name:    "duplicates after normalization",
			pageURL: "https://example.org/",
			body: `
				<a href="https://EXAMPLE.COM">First</a>
				<a href="https://example.com/">Second</a>
				<a href="https://example.com:443/">Third</a>
				<a href="https://example.com/#top">Fourth</a>
			`,
			want: []string{
				"https://example.com/",
			},
		},
		{
			name:    "remove fragments",
			pageURL: "https://example.com/",
			body: `
				<a href="/news#first">First</a>
				<a href="/news#second">Second</a>
				<a href="/about#contacts">Contacts</a>
			`,
			want: []string{
				"https://example.com/news",
				"https://example.com/about",
			},
		},
		{
			name:    "ignore self references",
			pageURL: "https://example.com/news",
			body: `
				<a href="">Empty</a>
				<a href="#top">Top</a>
				<a href="/news">Current page</a>
				<a href="https://EXAMPLE.COM:443/news#top">
					Current page again
				</a>
				<a href="/about">About</a>
			`,
			want: []string{
				"https://example.com/about",
			},
		},
		{
			name:    "unsupported schemes",
			pageURL: "https://example.com/",
			body: `
				<a href="mailto:user@example.com">Mail</a>
				<a href="javascript:void(0)">JS</a>
				<a href="tel:+123456789">Phone</a>
				<a href="ftp://example.com/file">FTP</a>
				<a href="data:text/plain,hello">Data</a>
				<a href="/about">About</a>
			`,
			want: []string{
				"https://example.com/about",
			},
		},
		{
			name:    "malformed links",
			pageURL: "https://example.com/",
			body: `
				<a href="invalid%url">Invalid</a>
				<a href="https://">Missing host</a>
				<a href="https://[broken">Invalid IPv6</a>
				<a href="/valid">Valid</a>
			`,
			want: []string{
				"https://example.com/valid",
			},
		},
		{
			name:    "nested elements",
			pageURL: "https://example.com/",
			body: `
				<html>
					<body>
						<div>
							<section>
								<p>
									<a href="/deep">Deep link</a>
								</p>
							</section>
						</div>
						<footer>
							<a href="/contacts">Contacts</a>
						</footer>
					</body>
				</html>
			`,
			want: []string{
				"https://example.com/deep",
				"https://example.com/contacts",
			},
		},
		{
			name:    "whitespace in href",
			pageURL: "https://example.com/",
			body: `
				<a href="   /about   ">About</a>
				<a href="   ">Empty</a>
			`,
			want: []string{
				"https://example.com/about",
			},
		},
		{
			name:    "anchor without href",
			pageURL: "https://example.com/",
			body: `
				<a id="top">Top</a>
				<a class="menu">Menu</a>
				<a class="menu" href="/about">About</a>
			`,
			want: []string{
				"https://example.com/about",
			},
		},
		{
			name:    "ignore non-anchor elements",
			pageURL: "https://example.com/",
			body: `
				<img src="/image.png">
				<script src="/script.js"></script>
				<link href="/style.css" rel="stylesheet">
				<iframe src="/frame"></iframe>
				<a href="/about">About</a>
			`,
			want: []string{
				"https://example.com/about",
			},
		},
		{
			name:    "absolute base URL",
			pageURL: "https://example.com/news/",
			body: `
				<html>
					<head>
						<base href="https://example.org/articles/">
					</head>
					<body>
						<a href="first.html">First</a>
						<a href="/contacts">Contacts</a>
					</body>
				</html>
			`,
			want: []string{
				"https://example.org/articles/first.html",
				"https://example.org/contacts",
			},
		},
		{
			name:    "relative base URL",
			pageURL: "https://example.com/news/index.html",
			body: `
				<base href="../articles/">
				<a href="first.html">First</a>
			`,
			want: []string{
				"https://example.com/articles/first.html",
			},
		},
		{
			name:    "empty href with base URL",
			pageURL: "https://example.com/news",
			body: `
				<base href="https://example.org/">
				<a href="">Base page</a>
			`,
			want: []string{
				"https://example.org/",
			},
		},
		{
			name:    "fragment with base URL",
			pageURL: "https://example.com/news",
			body: `
				<base href="https://example.org/">
				<a href="#contacts">Contacts</a>
			`,
			want: []string{
				"https://example.org/",
			},
		},
		{
			name:    "self reference with different base",
			pageURL: "https://example.com/news",
			body: `
				<base href="https://example.org/">
				<a href="https://example.com/news#top">Self</a>
				<a href="/about">About</a>
			`,
			want: []string{
				"https://example.org/about",
			},
		},
		{
			name:    "invalid base fallback",
			pageURL: "https://example.com/news/index.html",
			body: `
				<base href="invalid%url">
				<a href="article.html">Article</a>
			`,
			want: []string{
				"https://example.com/news/article.html",
			},
		},
		{
			name:    "preserve query parameters",
			pageURL: "https://example.com/",
			body: `
				<a href="/news?id=1">First</a>
				<a href="/news?id=2">Second</a>
				<a href="/news?b=2&amp;a=1">Third</a>
			`,
			want: []string{
				"https://example.com/news?id=1",
				"https://example.com/news?id=2",
				"https://example.com/news?b=2&a=1",
			},
		},
		{
			name:    "preserve escaped path",
			pageURL: "https://example.com/",
			body: `
				<a href="/a%2Fb">Encoded</a>
				<a href="/a/b">Not encoded</a>
			`,
			want: []string{
				"https://example.com/a%2Fb",
				"https://example.com/a/b",
			},
		},
		{
			name:    "page without links",
			pageURL: "https://example.com/",
			body: `
				<html>
					<body>
						<p>No links here.</p>
					</body>
				</html>
			`,
			want: []string{},
		},
		{
			name:    "empty HTML",
			pageURL: "https://example.com/",
			body:    "",
			want:    []string{},
		},
		{
			name:    "invalid page URL",
			pageURL: "invalid%url",
			body:    `<a href="/about">About</a>`,
			wantErr: true,
		},
		{
			name:    "relative page URL",
			pageURL: "/news/index.html",
			body:    `<a href="/about">About</a>`,
			wantErr: true,
		},
		{
			name:    "unsupported page URL scheme",
			pageURL: "ftp://example.com/",
			body:    `<a href="/about">About</a>`,
			wantErr: true,
		},
		{
			name:    "page URL without hostname",
			pageURL: "https://",
			body:    `<a href="/about">About</a>`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := extractLinks(
				tt.pageURL,
				[]byte(tt.body),
			)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if !slices.Equal(got, tt.want) {
				t.Fatalf(
					"got %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestExtractBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		pageURL string
		body    string
		want    string
	}{
		{
			name:    "base absent",
			pageURL: "https://example.com/news/index.html",
			body: `
				<html>
					<head></head>
					<body>Hello</body>
				</html>
			`,
			want: "https://example.com/news/index.html",
		},
		{
			name:    "absolute base",
			pageURL: "https://example.com/",
			body: `
				<base href="https://example.org/articles/">
			`,
			want: "https://example.org/articles/",
		},
		{
			name:    "relative base",
			pageURL: "https://example.com/news/index.html",
			body: `
				<base href="/articles/">
			`,
			want: "https://example.com/articles/",
		},
		{
			name:    "parent directory base",
			pageURL: "https://example.com/news/index.html",
			body: `
				<base href="../articles/">
			`,
			want: "https://example.com/articles/",
		},
		{
			name:    "relative directory base",
			pageURL: "https://example.com/news/index.html",
			body: `
				<base href="articles/">
			`,
			want: "https://example.com/news/articles/",
		},
		{
			name:    "protocol relative base",
			pageURL: "https://example.com/",
			body: `
				<base href="//example.org/articles/">
			`,
			want: "https://example.org/articles/",
		},
		{
			name:    "multiple base elements",
			pageURL: "https://example.com/",
			body: `
				<base href="https://example.org/">
				<base href="https://go.dev/">
			`,
			want: "https://example.org/",
		},
		{
			name:    "base without href",
			pageURL: "https://example.com/",
			body: `
				<base target="_blank">
			`,
			want: "https://example.com/",
		},
		{
			name:    "base without href before valid base",
			pageURL: "https://example.com/",
			body: `
				<base target="_blank">
				<base href="https://example.org/">
			`,
			want: "https://example.org/",
		},
		{
			name:    "invalid base",
			pageURL: "https://example.com/",
			body: `
				<base href="invalid%url">
			`,
			want: "https://example.com/",
		},
		{
			name:    "invalid first base before valid base",
			pageURL: "https://example.com/",
			body: `
				<base href="invalid%url">
				<base href="https://example.org/">
			`,
			want: "https://example.com/",
		},
		{
			name:    "unsupported base scheme",
			pageURL: "https://example.com/",
			body: `
				<base href="ftp://example.org/">
			`,
			want: "https://example.com/",
		},
		{
			name:    "base without hostname",
			pageURL: "https://example.com/",
			body: `
				<base href="https://">
			`,
			want: "https://example.com/",
		},
		{
			name:    "empty base href",
			pageURL: "https://example.com/news/index.html",
			body: `
				<base href="">
			`,
			want: "https://example.com/news/index.html",
		},
		{
			name:    "empty first base before valid base",
			pageURL: "https://example.com/",
			body: `
				<base href="">
				<base href="https://example.org/">
			`,
			want: "https://example.com/",
		},
		{
			name:    "whitespace in base href",
			pageURL: "https://example.com/",
			body: `
				<base href="   /articles/   ">
			`,
			want: "https://example.com/articles/",
		},
		{
			name:    "base inside HTML comment",
			pageURL: "https://example.com/",
			body: `
				<!-- <base href="https://example.org/"> -->
			`,
			want: "https://example.com/",
		},
		{
			name:    "empty HTML",
			pageURL: "https://example.com/",
			body:    "",
			want:    "https://example.com/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, err := url.Parse(tt.pageURL)
			if err != nil {
				t.Fatalf("failed to parse page URL: %v", err)
			}

			doc, err := html.Parse(strings.NewReader(tt.body))
			if err != nil {
				t.Fatalf("failed to parse HTML: %v", err)
			}

			got := extractBaseURL(doc, page)

			if got == nil {
				t.Fatal("expected base URL, got nil")
			}

			if got.String() != tt.want {
				t.Fatalf(
					"got %q, want %q",
					got.String(),
					tt.want,
				)
			}
		})
	}
}
