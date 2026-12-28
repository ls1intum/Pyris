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
func (w *Worker) Cancel(base string, units []api.LectureUnitPageDTO) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, dto := range units {
		key := identity(base, dto)
		for _, j := range w.active {
			if j.unit == key {
				j.cancel()
			}
		}
	}
}

func (w *Worker) heartbeat(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for base, up := range w.upstreams {
		if w.beating[base] {
			continue
		}
		ids := []string{}
		for key := range w.active {
			if key.upstream == base {
				ids = append(ids, key.id)
			}
		}
		if len(ids) == 0 && time.Since(up.seen) > expiry {
			delete(w.upstreams, base)
			maps.DeleteFunc(w.failing, func(k [2]string, _ bool) bool { return k[1] == base })
			continue
		}
		slices.Sort(ids)
		w.beating[base] = true
		w.tasks.Go(ctx, func() {
			// Older Artemis versions read only activeJobTokens. In both
			// fields send run IDs, never callback credentials of new jobs.
			body := map[string]any{"bootId": w.boot, "activeRunIds": ids, "activeJobTokens": ids}
			var reply struct {
				RevokedRunIDs []string `json:"revokedRunIds"`
				Legacy        []string `json:"revokedJobTokens"`
			}
			err := w.post(ctx, up, "heartbeat", body, &reply, time.Duration(w.cfg.HeartbeatTimeoutSeconds*float64(time.Second)))
			w.mu.Lock()
			defer w.mu.Unlock()
			delete(w.beating, base)
			if ctx.Err() == nil {
				w.outage(up, "Artemis worker heartbeat failed", err)
			}
			if err != nil {
				return
			}
			if len(reply.RevokedRunIDs) == 0 {
				reply.RevokedRunIDs = reply.Legacy
			}
			for _, id := range reply.RevokedRunIDs {
				if j := w.active[run{base, id}]; j != nil {
					j.cancel()
				}
			}
		})
	}
}
