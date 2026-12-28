package worker

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

// Cancel stops an older ingestion before deletion, so a slow vision request
// cannot finish later and recreate the material.
func (w *Worker) CancelUnits(baseURL string, units []api.LectureUnitPageDTO) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, unit := range units {
		key := keyOf(baseURL, unit)
		for _, running := range w.activeJobs {
			if running.unit == key {
				running.cancel()
			}
		}
	}
}

func (w *Worker) sendHeartbeats(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for baseURL, artemis := range w.installations {
		if w.pendingHeartbeats[baseURL] {
			continue
		}
		runIDs := []string{}
		for key := range w.activeJobs {
			if key.installation == baseURL {
				runIDs = append(runIDs, key.id)
			}
		}
		if len(runIDs) == 0 && time.Since(artemis.lastSeen) > installationExpiry {
			delete(w.installations, baseURL)
			maps.DeleteFunc(w.outages, func(outage [2]string, _ bool) bool { return outage[1] == baseURL })
			continue
		}
		slices.Sort(runIDs)
		w.pendingHeartbeats[baseURL] = true
		w.tasks.Go(ctx, func() {
			// Older Artemis versions read only activeJobTokens. In both
			// fields send run IDs, never callback credentials of new jobs.
			body := map[string]any{"bootId": w.bootID, "activeRunIds": runIDs, "activeJobTokens": runIDs}
			var reply struct {
				RevokedRunIDs []string `json:"revokedRunIds"`
				Legacy        []string `json:"revokedJobTokens"`
			}
			err := w.post(ctx, artemis, "heartbeat", body, &reply, time.Duration(w.cfg.HeartbeatTimeoutSeconds*float64(time.Second)))
			w.mu.Lock()
			defer w.mu.Unlock()
			delete(w.pendingHeartbeats, baseURL)
			if ctx.Err() == nil {
				w.recordOutcome(artemis, "Artemis worker heartbeat failed", err)
			}
			if err != nil {
				return
			}
			if len(reply.RevokedRunIDs) == 0 {
				reply.RevokedRunIDs = reply.Legacy
			}
			for _, runID := range reply.RevokedRunIDs {
				if running := w.activeJobs[runKey{baseURL, runID}]; running != nil {
					running.cancel()
				}
			}
		})
	}
}
