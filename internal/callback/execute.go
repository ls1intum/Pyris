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
func Execute(ctx context.Context, sender *Sender, run func() (Fields, error)) error {
	start := time.Now()
	fields, err := guard.Call(ctx, run)
	attributes := []any{"duration", time.Since(start).Round(time.Millisecond)}
	if sender.contentID != nil {
		attributes = append(attributes, "id", *sender.contentID)
	}
	switch {
	case ctx.Err() != nil:
		slog.InfoContext(ctx, "Run canceled", attributes...)
		return ctx.Err()
	case err != nil:
		slog.ErrorContext(ctx, "Run failed", append(attributes, "error", logText(err))...)
	default:
		slog.InfoContext(ctx, "Run finished", attributes...)
	}
	if !sender.Finish(fields, err) && err == nil {
		err = errors.New("terminal callback failed")
	}
	return err
}
