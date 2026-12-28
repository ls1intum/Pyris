package server

import (
	"net/http"

	"github.com/ls1intum/Pyris/internal/config"
)

func forbidden(w http.ResponseWriter) {
	reject(w, 403, config.AdmissionError{Type: "not_authorized", Message: "Permission denied"})
}

type keyContext struct{}

func authorized(w http.ResponseWriter, r *http.Request, url string) bool {
	key := r.Context().Value(keyContext{}).(*config.APIKey)
	if !key.Permits(url) {
		forbidden(w)
		return false
	}
	if _, ok := config.NormalizeBaseURL(url); !ok {
		invalid(w, "Invalid Artemis base URL (value_error)")
		return false
	}
	return true
}
