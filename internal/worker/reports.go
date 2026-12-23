package worker

import (
	"context"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
)

// An invalid claim must not occupy an ingestion slot for the duration of a
// callback outage. As in the previous worker, allow four concurrent reports
// and 32 queued failures. When Artemis comes back, unreported leases expire.
func (w *Worker) report(ctx context.Context, up upstream, settings api.PipelineExecutionSettingsDTO, id *int, cause error) {
	select {
	case w.reports <- struct{}{}:
	default:
		slog.Warn("Artemis claim failure queue full", "upstream", up.base)
		return
	}
	settings.ArtemisBaseUrl = up.base
	w.tasks.Go(ctx, func() {
		defer func() { <-w.reports }()
		select {
		case w.reporting <- struct{}{}:
			defer func() { <-w.reporting }()
		case <-ctx.Done():
			return
		}
		cb := callback.New(ctx, w.http, callback.Ingestion, settings, id)
		cb.Finish(nil, callback.Failure("", "Invalid lecture ingestion job.", cause))
	})
}
