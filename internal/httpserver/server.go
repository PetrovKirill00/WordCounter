package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"WordCounter/internal/database"
	"WordCounter/internal/storage"
	"WordCounter/internal/wordcounter"

	"github.com/jackc/pgx/v5/pgtype"
)

func mapToCountItems(counts map[string]int64) []storage.CountItem {
	items := make([]storage.CountItem, 0, len(counts))

	for word, count := range counts {
		items = append(items, storage.CountItem{
			Word:  word,
			Delta: count,
		})
	}

	return items
}

type WordCountResponse struct {
	Word       string  `json:"word"`
	Count      int64   `json:"count"`
	Definition *string `json:"definition"`
}

func toWordCountResponse(wc database.WordCount) WordCountResponse {
	result := WordCountResponse{
		Word:  wc.Word,
		Count: wc.Count,
	}
	if wc.Definition.Valid {
		result.Definition = &wc.Definition.String
	}
	return result
}

type WordCount struct {
	Word       string
	Count      int64
	Definition pgtype.Text
}

type WordStore interface {
	AddCountBatch(ctx context.Context, params storage.AddCountBatchParams) (int64, error)
	GetWordCount(ctx context.Context, word string) (database.WordCount, error)
	ListCounts(ctx context.Context) ([]wordcounter.WordCount, error)
	AuthenticateClient(ctx context.Context, clientName, password string) (string, error)
	CreateClient(ctx context.Context, clientName, password string) error
	SetClientActive(ctx context.Context, clientName string, isActive bool) error
	ListClients(ctx context.Context) ([]database.ListClientsRow, error)
}

func NewHandler(store WordStore) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /greet", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Hello, world!"))
	})

	mux.HandleFunc("POST /count", func(w http.ResponseWriter, r *http.Request) {
		clientName, role, ok := authenticate(w, r, store)

		if !ok {
			return
		}

		if !canSubmitBatch(role) {
			http.Error(w, "access forbidden", http.StatusForbidden)
			return
		}

		var reader io.Reader

		switch r.Header.Get("Content-Type") {
		case "text/plain":
			reader = r.Body

		case "application/json":
			type CountRequest struct {
				Text string `json:"text"`
			}

			var req CountRequest
			err := json.NewDecoder(r.Body).Decode(&req)
			if err != nil {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}

			reader = strings.NewReader(req.Text)

		default:
			http.Error(w, "unsupported content type", http.StatusUnsupportedMediaType)
			return
		}

		counts, err := wordcounter.CountWords(reader)
		if err != nil {
			http.Error(w, "failed to read body", http.StatusBadRequest)
			return
		}

		var url *string
		sourceURL := r.Header.Get("X-Source-URL")
		if sourceURL != "" {
			url = &sourceURL
		}

		_, err = store.AddCountBatch(r.Context(), storage.AddCountBatchParams{
			ClientName: clientName,
			URL:        url,
			Items:      mapToCountItems(counts),
		})
		if err != nil {
			http.Error(w, "failed to save count batch", http.StatusInternalServerError)
			return
		}
	})

	mux.HandleFunc("POST /clients", func(w http.ResponseWriter, r *http.Request) {
		_, role, ok := authenticate(w, r, store)
		if !ok {
			return
		}

		if role != "admin" {
			http.Error(w, "access forbidden", http.StatusForbidden)
			return
		}

		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "unsupported content type", http.StatusUnsupportedMediaType)
			return
		}

		type CreateClientRequest struct {
			Name     string `json:"name"`
			Password string `json:"password"`
		}

		var req CreateClientRequest

		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}

		if req.Name == "" {
			http.Error(w, "name is empty", http.StatusBadRequest)
			return
		}
		if req.Password == "" {
			http.Error(w, "password is empty", http.StatusBadRequest)
			return
		}

		err = store.CreateClient(r.Context(), req.Name, req.Password)

		if errors.Is(err, storage.ErrClientAlreadyExists) {
			http.Error(w, "this client already exists", http.StatusConflict)
			return
		}

		if err != nil {
			http.Error(w, "failed to create client", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)

	})

	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		sortedCounts, err := store.ListCounts(r.Context())
		if err != nil {
			http.Error(w, "failed to list counts", http.StatusInternalServerError)
			return
		}

		bytes, err := json.Marshal(sortedCounts)
		if err != nil {
			http.Error(w, "failed to count words", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	})

	mux.HandleFunc("GET /words/{word}", func(w http.ResponseWriter, r *http.Request) {
		word := r.PathValue("word")
		if word == "" {
			http.Error(w, "trying to get empty word", http.StatusBadRequest)
			return
		}
		dbwc, err := store.GetWordCount(r.Context(), word)
		if errors.Is(err, storage.ErrNotFound) {
			http.Error(w, "no such word exists", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "failed to get word count", http.StatusInternalServerError)
			return
		}
		rwc := toWordCountResponse(dbwc)
		bytes, err := json.Marshal(rwc)
		if err != nil {
			http.Error(w, "failed to marshal word count", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	})

	mux.HandleFunc("PATCH /clients/{name}/status", func(w http.ResponseWriter, r *http.Request) {
		_, role, ok := authenticate(w, r, store)

		if !ok {
			return
		}

		if role != "admin" {
			http.Error(w, "access forbidden", http.StatusForbidden)
			return
		}
		targetClientName := r.PathValue("name")
		if targetClientName == "" {
			http.Error(w, "client name is empty", http.StatusBadRequest)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "unsupported content type", http.StatusUnsupportedMediaType)
			return
		}

		type SetClientStatusRequest struct {
			IsActive *bool `json:"is_active"`
		}

		var req SetClientStatusRequest

		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}

		if req.IsActive == nil {
			http.Error(w, "is_active field is required", http.StatusBadRequest)
			return
		}
		err = store.SetClientActive(r.Context(), targetClientName, *req.IsActive)
		if errors.Is(err, storage.ErrClientNotFound) {
			http.Error(w, "client not fount", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "unable to set active client", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /clients", func(w http.ResponseWriter, r *http.Request) {
		_, role, ok := authenticate(w, r, store)

		if !ok {
			return
		}

		if role != "admin" {
			http.Error(w, "not an admin", http.StatusForbidden)
			return
		}

		clients, err := store.ListClients(r.Context())
		if err != nil {
			http.Error(w, "failed to list clients", http.StatusInternalServerError)
			return
		}
		type ClientResponse struct {
			Name     string `json:"name"`
			IsActive bool   `json:"is_active"`
		}
		result := make([]ClientResponse, 0, len(clients))
		for _, client := range clients {
			result = append(result, ClientResponse{
				Name:     client.Name,
				IsActive: client.IsActive,
			})
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			return
		}
	})

	return mux
}

func ListenAndServe(addr string, storage WordStore) error {
	server := http.Server{
		Addr:         addr,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  120 * time.Second,
		Handler:      NewHandler(storage),
	}

	err := server.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}
