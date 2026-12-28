package worker

// This file reports jobs that could not be read.

import (
	"context"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
)

// reportInvalidJob tells the installation that a job has failed, without
// waiting for it. Four reports run at the same time and 32 more can wait. Any
// further report is dropped, and Artemis notices the missing lease. A report
// must not occupy a slot, because it can take minutes while Artemis is down.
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
