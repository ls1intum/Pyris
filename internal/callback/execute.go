package callback

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
)

func RunID(settings api.PipelineExecutionSettingsDTO) string {
	if id := api.Value(settings.RunId); id != "" {
		return id
	}
	return string(settings.AuthenticationToken)
}

// Execute closes the delivery stream exactly once, including when a
// provider panics. A revoked job no longer owns its callback lease.
func Execute(ctx context.Context, s *Sender, run func() (Fields, error)) error {
	start := time.Now()
	fields, err := guard.Call(ctx, run)
	attrs := []any{"duration", time.Since(start).Round(time.Millisecond)}
	if s.id != nil {
		attrs = append(attrs, "id", *s.id)
	}
	switch {
	case ctx.Err() != nil:
		slog.InfoContext(ctx, "Run canceled", attrs...)
		return ctx.Err()
	case err != nil:
		slog.ErrorContext(ctx, "Run failed", append(attrs, "error", describe(err))...)
	default:
		slog.InfoContext(ctx, "Run finished", attrs...)
	}
	if !s.Finish(fields, err) && err == nil {
		err = errors.New("terminal callback failed")
	}
	return err
}
