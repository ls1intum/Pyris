package server

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// recorder keeps what the request log needs. The body never appears there.
type recorder struct {
	http.ResponseWriter
	status int
	reason string
}

func (w *recorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Artemis polls the health and ingestion state all day, and proxies and
// scanners ask for pages that do not exist. Both would bury the runs in the log.
func (w *recorder) log(r *http.Request, duration time.Duration) {
	if w.status < 400 && r.Method == http.MethodGet || w.status == 404 && !strings.HasPrefix(r.URL.Path, "/api/") {
		return
	}
	attrs := []any{"method", r.Method, "path", r.URL.Path, "status", w.status, "duration", duration.Round(time.Millisecond)}
	if w.status < 400 {
		slog.InfoContext(r.Context(), "HTTP request", attrs...)
		return
	}
	if w.reason != "" {
		attrs = append(attrs, "reason", w.reason)
	}
	slog.WarnContext(r.Context(), "HTTP request rejected", attrs...)
}
