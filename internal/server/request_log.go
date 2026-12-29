package server

// This file logs HTTP requests.

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// responseRecorder remembers what the log needs. The body never appears there.
type responseRecorder struct {
	http.ResponseWriter
	// status is 200 until something else is set, like in net/http.
	status int
	// reason explains a refused request to the operator. See [noteReason].
	reason string
}

// WriteHeader remembers the status and passes it on.
func (w *responseRecorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// log writes one line for the request, unless it is harmless. Artemis asks for
// the health and the state of lectures all day, and scanners ask for pages that
// do not exist. Both would hide the runs in the log.
func (w *responseRecorder) log(r *http.Request, duration time.Duration) {
	if w.status < 400 && r.Method == http.MethodGet || w.status == 404 && !strings.HasPrefix(r.URL.Path, "/api/") {
		return
	}
	attributes := []any{"method", r.Method, "path", r.URL.Path, "status", w.status, "duration", duration.Round(time.Millisecond)}
	if w.status < 400 {
		slog.InfoContext(r.Context(), "HTTP request", attributes...)
		return
	}
	if w.reason != "" {
		attributes = append(attributes, "reason", w.reason)
	}
	slog.WarnContext(r.Context(), "HTTP request rejected", attributes...)
}
