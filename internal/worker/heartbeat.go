package worker

// This file renews the leases and stops jobs.

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

// CancelUnits stops the running jobs for the given lecture units. Call it
// before the units are deleted. A slow model call could otherwise finish later
// and create the content again.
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

// sendHeartbeats renews the leases at every known installation, in parallel. An
// installation whose last heartbeat is still on its way is skipped.
//
// An installation without jobs that has not announced itself for a while is
// forgotten.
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
			// Older Artemis versions only read activeJobTokens. Both fields
			// contain run IDs, never the credential of a new job.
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
			// Older versions use the other name in the reply as well.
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
