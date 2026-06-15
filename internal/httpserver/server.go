package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"WordCounter/internal/storage"
	"WordCounter/internal/wordcounter"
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

type WordStore interface {
	AddCountBatch(ctx context.Context, params storage.AddCountBatchParams) (int64, error)
	ListCounts(ctx context.Context) ([]wordcounter.WordCount, error)
}

func NewHandler(store WordStore) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /greet", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Hello, world!"))
	})

	mux.HandleFunc("POST /count", func(w http.ResponseWriter, r *http.Request) {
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

		clientName := r.Header.Get("X-Client-Name")
		if clientName == "" {
			clientName = "local"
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
