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
func (w *Worker) reportInvalidJob(ctx context.Context, artemis installation, settings api.PipelineExecutionSettingsDTO, unitID *int, cause error) {
	select {
	case w.queuedReports <- struct{}{}:
	default:
		slog.Warn("Artemis claim failure queue full", "upstream", artemis.baseURL)
		return
	}
	settings.ArtemisBaseUrl = artemis.baseURL
	w.tasks.Go(ctx, func() {
		defer func() { <-w.queuedReports }()
		select {
		case w.runningReports <- struct{}{}:
			defer func() { <-w.runningReports }()
		case <-ctx.Done():
			return
		}
		sender := callback.NewSender(ctx, w.http, callback.PipelineIngestion, settings, unitID)
		sender.Finish(nil, callback.Failure("", "Invalid lecture ingestion job.", cause))
	})
}
