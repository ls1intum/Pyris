package server

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// recorder keeps what the request log needs. The body never appears there.
type responseRecorder struct {
	http.ResponseWriter
	status int
	reason string
}

func (w *responseRecorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Artemis polls the health and ingestion state all day, and proxies and
// scanners ask for pages that do not exist. Both would bury the runs in the log.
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
