package server

// This file checks which installation a key may act for.

import (
	"net/http"

	"github.com/ls1intum/Pyris/internal/config"
)

// rejectForbidden answers with 403. The response does not say why.
func rejectForbidden(w http.ResponseWriter) {
	reject(w, 403, config.AdmissionError{Type: "not_authorized", Message: "Permission denied"})
}

// apiKeyContextKey is the key under which [Server.Handler] stores the API key
// of the request.
type apiKeyContextKey struct{}

// permitsInstallation checks the installation that a request names, and answers
// the request itself if it is not allowed. The caller must stop if the result
// is false.
func permitsInstallation(w http.ResponseWriter, r *http.Request, baseURL string) bool {
	key := r.Context().Value(apiKeyContextKey{}).(*config.APIKey)
	if !key.Permits(baseURL) {
		rejectForbidden(w)
		return false
	}
	if _, ok := config.NormalizeBaseURL(baseURL); !ok {
		rejectInvalid(w, "Invalid Artemis base URL (value_error)")
		return false
	}
	return true
}
