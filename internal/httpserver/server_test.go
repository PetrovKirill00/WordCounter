package httpserver

import (
	"WordCounter/internal/database"
	"WordCounter/internal/storage"
	"WordCounter/internal/wordcounter"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func doPostRequest(t *testing.T, server *httptest.Server, contentType string, reader io.Reader) {
	t.Helper()
	client := server.Client()

	req, err := http.NewRequest("POST", server.URL+"/count", reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	req.SetBasicAuth("local", "testpass")

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("expected status 200, got %d, body: %q", response.StatusCode, string(body))
	}
}

func doGetRequest(t *testing.T, server *httptest.Server, addToURL string) []byte {
	t.Helper()
	client := server.Client()

	response, err := client.Get(server.URL + addToURL)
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

	createdName     string
	createdPassword string

	updatedClientName string
	updatedIsActive   bool

	createClientErr error

	setClientActiveError error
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

func (s *fakeStore) GetWordCount(ctx context.Context, word string) (database.WordCount, error) {
	count, exists := s.counts[word]
	if !exists {
		return database.WordCount{}, storage.ErrNotFound
	}
	return database.WordCount{
		Word:  word,
		Count: count,
	}, nil
}

func (s *fakeStore) AuthenticateClient(ctx context.Context, clientName, password string) (string, error) {
	if clientName == "local" && password == "testpass" {
		return "crawler", nil
	}
	if clientName == "admin" && password == "adminpass" {
		return "admin", nil
	}

	return "", storage.ErrInvalidCredentials
}

func (s *fakeStore) CreateClient(ctx context.Context, clientName, password string) error {
	s.createdName = clientName
	s.createdPassword = password
	return s.createClientErr
}

func (s *fakeStore) SetClientActive(ctx context.Context, clientName string, isActive bool) error {
	s.updatedClientName = clientName
	s.updatedIsActive = isActive
	return s.setClientActiveError
}

func (s *fakeStore) ListClients(ctx context.Context) ([]database.ListClientsRow, error) {
	return []database.ListClientsRow{
		{
			Name:     "crawler-01",
			IsActive: true,
		},
		{
			Name:     "crawler-02",
			IsActive: false,
		},
	}, nil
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
	got := string(doGetRequest(t, server, "/stats"))

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCountWithoutAuth(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/count",
		strings.NewReader("hello world"),
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "text/plain")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got status %d, want 401", response.StatusCode)
	}
}

func TestCountInvalidPassword(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/count",
		strings.NewReader("hello world"),
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "text/plain")
	req.SetBasicAuth("local", "wrongpass")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got status %d, want 401", response.StatusCode)
	}
}

func TestCountForbidden(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/count",
		strings.NewReader("hello world"),
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "text/plain")
	req.SetBasicAuth("admin", "adminpass")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("got status %d, want 403", response.StatusCode)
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
	got := string(doGetRequest(t, server, "/stats"))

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
	got := string(doGetRequest(t, server, "/stats"))

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGetSingleWord(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	store.counts["hello"] = 5

	want := `{"word":"hello","count":5,"definition":null}`
	got := string(doGetRequest(t, server, "/words/hello"))

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestToWordCountResponse(t *testing.T) {
	tests := []struct {
		name       string
		definition pgtype.Text
		wantNil    bool
		wantText   string
	}{
		{
			name:       "valid definition",
			definition: pgtype.Text{String: "A greeting", Valid: true},
			wantNil:    false,
			wantText:   "A greeting",
		},
		{
			name:       "invalid definition",
			definition: pgtype.Text{String: "ignored", Valid: false},
			wantNil:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbwc := database.WordCount{
				Definition: tt.definition,
			}
			rwc := toWordCountResponse(dbwc)
			if tt.wantNil {
				if rwc.Definition != nil {
					t.Fatal("expected nil definition")
				}
			} else {
				if rwc.Definition == nil {
					t.Fatal("expected non-nil definition")
				}
				if *rwc.Definition != tt.wantText {
					t.Fatalf("got definition %q, want definition %q", *rwc.Definition, tt.wantText)
				}
			}
		})
	}
}

func TestGetSingleWordNotFound(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()
	client := server.Client()

	response, err := client.Get(server.URL + "/words/unknown")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("expected status 404, got %d, body %q", response.StatusCode, string(body))
	}
}

func TestCreateClientSuccess(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/clients",
		strings.NewReader(`{"name":"crawler-01","password":"secret123"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", "adminpass")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusCreated {
		t.Fatalf("got status %d, want 201", response.StatusCode)
	}

	if store.createdName != "crawler-01" {
		t.Fatalf("got name %q, want %q", store.createdName, "crawler-01")
	}

	if store.createdPassword != "secret123" {
		t.Fatalf("got password %q, want %q", store.createdPassword, "secret123")
	}
}

func TestSetClientActive(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPatch,
		server.URL+"/clients/crawler-01/status",
		strings.NewReader(`{"is_active":true}`),
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", "adminpass")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("got status %d, want 204", response.StatusCode)
	}
	if store.updatedClientName != "crawler-01" {
		t.Fatalf("got name %q, want %q", store.updatedClientName, "crawler-01")
	}
	if !store.updatedIsActive {
		t.Fatal("expected isActive to be true")
	}
}

func TestListClientsSuccess(t *testing.T) {
	store := newFakeStore()
	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodGet,
		server.URL+"/clients",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("admin", "adminpass")
	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("got status %d, want 200", response.StatusCode)
	}

	type ClientResponse struct {
		Name     string `json:"name"`
		IsActive bool   `json:"is_active"`
	}
	var clients []ClientResponse
	err = json.NewDecoder(response.Body).Decode(&clients)
	if err != nil {
		t.Fatal(err)
	}
	if len(clients) != 2 {
		t.Fatalf("got %d clients, want 2", len(clients))
	}
	if clients[0].Name != "crawler-01" {
		t.Fatalf("got name %q, want crawler-01", clients[0].Name)
	}
	if clients[0].IsActive != true {
		t.Fatal("expected first client to be active")
	}
	if clients[1].Name != "crawler-02" {
		t.Fatalf("got name %q, want crawler-02", clients[1].Name)
	}
	if clients[1].IsActive != false {
		t.Fatal("expected second client to be inactive")
	}
}

func TestCreateClientAlreadyExists(t *testing.T) {
	store := newFakeStore()
	store.createClientErr = storage.ErrClientAlreadyExists

	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/clients",
		strings.NewReader(`{"name":"crawler-01","password":"secret123"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", "adminpass")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusConflict {
		t.Fatalf("got status %d, want 409", response.StatusCode)
	}
}

func TestSetClientActiveNotFound(t *testing.T) {
	store := newFakeStore()
	store.setClientActiveError = storage.ErrClientNotFound

	server := httptest.NewServer(NewHandler(store))
	defer server.Close()

	req, err := http.NewRequest(
		http.MethodPatch,
		server.URL+"/clients/unknown-client/status",
		strings.NewReader(`{"is_active":true}`),
	)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", "adminpass")

	client := server.Client()

	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("got status %d, want 404", response.StatusCode)
	}
}
