package telemetry

import (
	"context"
	"io"
	"log/slog"
)

type logAttributesKey struct{}

// logHandler marks every line of a run with its pipeline and the digest that
// Langfuse shows too, so that parallel runs can be told apart.
type logHandler struct{ slog.Handler }

// NewLogger writes one structured line per event.
func NewLogger(writer io.Writer) *slog.Logger {
	return slog.New(logHandler{slog.NewTextHandler(writer, nil)})
}

func (h logHandler) Handle(ctx context.Context, record slog.Record) error {
	if attributes, ok := ctx.Value(logAttributesKey{}).([]slog.Attr); ok {
		record.AddAttrs(attributes...)
	}
	return h.Handler.Handle(ctx, record)
}

func (h logHandler) WithAttrs(attributes []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attributes)}
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}
