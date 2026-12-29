package telemetry

// This file contains the log handler.

import (
	"context"
	"io"
	"log/slog"
)

// logAttributesKey is the key of the attributes that [StartRun] puts into the
// context.
type logAttributesKey struct{}

// logHandler adds the attributes of a run to every line that is logged with its
// context. Parallel runs can then be told apart. The digest is the same as in
// Langfuse.
type logHandler struct{ slog.Handler }

// NewLogger returns a logger that writes one line of key=value pairs per event.
func NewLogger(writer io.Writer) *slog.Logger {
	return slog.New(logHandler{slog.NewTextHandler(writer, nil)})
}

// Handle adds the attributes from ctx and passes the record on.
func (h logHandler) Handle(ctx context.Context, record slog.Record) error {
	if attributes, ok := ctx.Value(logAttributesKey{}).([]slog.Attr); ok {
		record.AddAttrs(attributes...)
	}
	return h.Handler.Handle(ctx, record)
}

// WithAttrs keeps the handler in place when [slog.Logger.With] derives a
// logger.
func (h logHandler) WithAttrs(attributes []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attributes)}
}

// WithGroup does the same for groups.
func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}
