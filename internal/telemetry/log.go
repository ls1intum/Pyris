package telemetry

import (
	"context"
	"io"
	"log/slog"
)

type logKey struct{}

// logHandler marks every line of a run with its pipeline and the digest that
// Langfuse shows too, so that parallel runs can be told apart.
type logHandler struct{ slog.Handler }

// NewLogger writes one structured line per event.
func NewLogger(w io.Writer) *slog.Logger {
	return slog.New(logHandler{slog.NewTextHandler(w, nil)})
}

func (h logHandler) Handle(ctx context.Context, record slog.Record) error {
	if attrs, ok := ctx.Value(logKey{}).([]slog.Attr); ok {
		record.AddAttrs(attrs...)
	}
	return h.Handler.Handle(ctx, record)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}
