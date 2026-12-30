package callback

// This file runs a pipeline and reports how it ended.

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
)

// RunID returns the ID of a run. Artemis versions without run IDs use the
// callback token instead. The result is therefore a secret and must not be
// logged.
func RunID(settings api.PipelineExecutionSettingsDTO) string {
	if id := api.Value(settings.RunId); id != "" {
		return id
	}
	return string(settings.AuthenticationToken)
}

// Execute runs a pipeline, logs its result and sends the last message. It also
// does so when the pipeline panics.
//
// A canceled run sends nothing. Its lease belongs to another run by then, or
// the process ends. Execute returns the error of the pipeline, or an error if
// only the last message could not be delivered.
func Execute(ctx context.Context, sender *Sender, run func() (Fields, error)) error {
	start := time.Now()
	fields, err := guard.Call(ctx, run)
	attributes := []any{"duration", time.Since(start).Round(time.Millisecond)}
	if sender.contentID != nil {
		attributes = append(attributes, "id", *sender.contentID)
	}
	usage, _ := fields["tokens"].([]llm.Usage)
	attributes = append(attributes, usageAttributes(usage)...)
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

// usageAttributes returns the names of the language models of a run and their
// total cost for the log. The cost is left out if it is unknown for a call,
// because a sum without this call would be too low.
func usageAttributes(usage []llm.Usage) []any {
	if len(usage) == 0 {
		return nil
	}
	var models []string
	var cost float64
	known := true
	for _, call := range usage {
		if !slices.Contains(models, call.Model) {
			models = append(models, call.Model)
		}
		if call.TotalCostUSD == nil {
			known = false
			continue
		}
		cost += *call.TotalCostUSD
	}
	attributes := []any{"models", strings.Join(models, ",")}
	if known {
		attributes = append(attributes, "cost_usd", math.Round(cost*1e6)/1e6)
	}
	return attributes
}
