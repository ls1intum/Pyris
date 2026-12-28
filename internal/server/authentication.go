package server

import (
	"net/http"

	"github.com/ls1intum/Pyris/internal/config"
)

func rejectForbidden(w http.ResponseWriter) {
	reject(w, 403, config.AdmissionError{Type: "not_authorized", Message: "Permission denied"})
}

type apiKeyContextKey struct{}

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
