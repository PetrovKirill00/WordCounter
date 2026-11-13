package httpserver

import (
	"WordCounter/internal/storage"
	"errors"
	"net/http"
)

func canSubmitBatch(role string) bool {
	return role == "crawler"
}

func authenticate(w http.ResponseWriter, r *http.Request, store WordStore) (string, string, bool) {
	clientName, password, ok := r.BasicAuth()
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="wordcounter"`)
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return "", "", false
	}

	role, err := store.AuthenticateClient(r.Context(), clientName, password)
	if errors.Is(err, storage.ErrInvalidCredentials) {
		w.Header().Set("WWW-Authenticate", `Basic realm="wordcounter"`)
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return "", "", false
	}
	if err != nil {
		http.Error(w, "authentication failed", http.StatusInternalServerError)
		return "", "", false
	}
	return clientName, role, true
}
