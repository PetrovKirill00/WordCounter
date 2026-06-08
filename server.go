package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

func myNewHandler(storage *MemoryStorage) http.Handler {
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

		counts, err := countWords(reader)
		if err != nil {
			http.Error(w, "failed to read body", http.StatusBadRequest)
			return
		}
		storage.Add(counts)
	})

	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		sortedCounts := storage.List()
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

func bootServer() {
	storage := NewMemoryStorage()
	handler := myNewHandler(storage)
	s := http.Server{
		Addr:         ":8080",
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  120 * time.Second,
		Handler:      handler,
	}
	err := s.ListenAndServe()
	if err != nil {
		if !errors.Is(err, http.ErrServerClosed) {
			panic(err)
		}
	}
}
