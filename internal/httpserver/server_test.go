package httpserver

import (
	"WordCounter/internal/storage"
	"WordCounter/internal/wordcounter"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doPostRequest(t *testing.T, server *httptest.Server, contentType string, reader io.Reader) {
	t.Helper()
	client := server.Client()

	response, err := client.Post(
		server.URL+"/count",
		contentType,
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("expected status 200, got %d, body: %q", response.StatusCode, string(body))
	}
}

func doGetCountRequest(t *testing.T, server *httptest.Server) []byte {
	t.Helper()
	client := server.Client()

	response, err := client.Get(server.URL + "/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("expected status 200, got %d, body: %q", response.StatusCode, string(body))
	}

	bytes, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return bytes
}

type fakeStore struct {
	counts map[string]int64
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		counts: make(map[string]int64),
	}
}

func (s *fakeStore) AddCountBatch(ctx context.Context, params storage.AddCountBatchParams) (int64, error) {
	for _, item := range params.Items {
		s.counts[item.Word] += item.Delta
	}
	return 1, nil
}

func (s *fakeStore) ListCounts(ctx context.Context) ([]wordcounter.WordCount, error) {
	result := make([]wordcounter.WordCount, 0, len(s.counts))

	for word, count := range s.counts {
		result = append(result, wordcounter.WordCount{
			Word:  word,
			Count: count,
		})
	}

	return wordcounter.StandardSortWordCounts(result), nil
}

func TestCountPlain(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	doPostRequest(
		t,
		server,
		"text/plain",
		strings.NewReader("go server go"),
	)

	want := `[{"word":"go","count":2},{"word":"server","count":1}]`
	got := string(doGetCountRequest(t, server))

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCountJSON(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	doPostRequest(
		t,
		server,
		"application/json",
		strings.NewReader(`{"text":"go server go"}`),
	)

	want := `[{"word":"go","count":2},{"word":"server","count":1}]`
	got := string(doGetCountRequest(t, server))

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCountMultipleRequests(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	doPostRequest(
		t,
		server,
		"text/plain",
		strings.NewReader("go go server"),
	)
	doPostRequest(
		t,
		server,
		"application/json",
		strings.NewReader(`{"text":"go go go"}`),
	)

	want := `[{"word":"go","count":5},{"word":"server","count":1}]`
	got := string(doGetCountRequest(t, server))

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
