package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/telemetry"
)

type runKey struct {
	installation string
	id           string
}

type unitKey struct {
	baseURL   string
	courseID  int
	lectureID int
	id        int
}

type job struct {
	started bool
	unit    unitKey
	cancel  context.CancelFunc
}

func (w *Worker) claimJobs(ctx, accept context.Context) {
	for _, artemis := range w.availableInstallations() {
		w.mu.Lock()
		slots := w.cfg.Capacity - len(w.activeJobs)
		w.mu.Unlock()
		if slots <= 0 || accept.Err() != nil {
			return
		}
		var response struct {
			Jobs []json.RawMessage `json:"jobs"`
		}
		request := map[string]any{"bootId": w.bootID, "maxJobs": slots}
		err := w.post(accept, artemis, "claim", request, &response, 30*time.Second)
		if accept.Err() == nil {
			w.mu.Lock()
			w.recordOutcome(artemis, "Artemis claim request failed", err)
			w.mu.Unlock()
		}
		if err != nil {
			continue
		}
		w.startJobs(ctx, artemis, response.Jobs[:min(slots, len(response.Jobs))])
	}
}

// Reserve the whole batch before starting expensive PDF decoding. The
// heartbeat loop can renew or revoke all leases while jobs are starting.
func (w *Worker) startJobs(ctx context.Context, artemis installation, rawJobs []json.RawMessage) {
	type pending struct {
		ctx      context.Context
		key      runKey
		job      *job
		settings api.PipelineExecutionSettingsDTO
		id       *int
		raw      json.RawMessage
	}
	var claimed []pending
	for _, raw := range rawJobs {
		var header struct {
			Settings api.PipelineExecutionSettingsDTO `json:"settings"`
			ID       *int                             `json:"lectureUnitId"`
			Unit     struct {
				ID      *int `json:"lectureUnitId"`
				Course  int  `json:"courseId"`
				Lecture int  `json:"lectureId"`
			} `json:"pyrisLectureUnit"`
		}
		// Keep usable credentials when another property is malformed: an
		// authenticated failure lets Artemis retry without waiting for expiry.
		_ = json.Unmarshal(raw, &header)
		if header.Settings.AuthenticationToken == "" {
			slog.Warn("Claimed lecture job has no callback token", "upstream", artemis.baseURL)
			continue
		}
		key := runKey{artemis.baseURL, callback.RunID(header.Settings)}
		id := header.Unit.ID
		if id == nil {
			id = header.ID
		}
		jobCtx, cancel := context.WithCancel(ctx)
		reserved := &job{unit: unitKey{header.Settings.ArtemisBaseUrl, header.Unit.Course, header.Unit.Lecture, api.Value(id)}, cancel: cancel}
		claimed = append(claimed, pending{jobCtx, key, reserved, header.Settings, id, raw})
	}
	w.mu.Lock()
	for _, next := range claimed {
		if _, exists := w.activeJobs[next.key]; exists || len(w.activeJobs) >= w.cfg.Capacity {
			next.job.cancel()
			continue
		}
		w.activeJobs[next.key] = next.job
	}
	w.mu.Unlock()
	for _, next := range claimed {
		if next.ctx.Err() != nil {
			w.release(next.key, next.job)
			continue
		}
		// jsontext reads a bytes.Buffer directly. Each job already
		// owns its raw bytes, including any base64 slide attachment.
		request, err := api.Decode[api.IngestionPipelineExecutionDto](bytes.NewBuffer(next.raw))
		if err == nil {
			_, validURL := config.NormalizeBaseURL(request.Settings.ArtemisBaseUrl)
			if !validURL || !artemis.apiKey.Permits(request.Settings.ArtemisBaseUrl) {
				err = errors.New("invalid installation for claimed job")
			}
			if issue := w.registry.ValidateRequest(config.FeatureLectureIngestion, request.Settings); issue != nil {
				err = issue
			}
		}
		if err != nil {
			slog.Warn("Claimed lecture job is invalid", "upstream", artemis.baseURL, "unit", api.Value(next.id), "error", err)
			// Only report malformed jobs back to the authenticated upstream,
			// never to an unvalidated URL in a broken response.
			w.release(next.key, next.job)
			w.reportInvalidJob(ctx, artemis, next.settings, next.id, err)
			continue
		}
		w.mu.Lock()
		if next.ctx.Err() == nil {
			next.job.unit = keyOf(request.Settings.ArtemisBaseUrl, request.PyrisLectureUnit)
			for key, other := range w.activeJobs {
				if key != next.key && other.unit == next.job.unit && other.started {
					other.cancel()
				}
			}
			next.job.started = true
		}
		w.mu.Unlock()
		w.tasks.Go(ctx, func() {
			defer w.release(next.key, next.job)
			if next.ctx.Err() != nil {
				return
			}
			ctx, finish := telemetry.StartRun(next.ctx, callback.PipelineIngestion, callback.RunID(request.Settings))
			sender := callback.NewSender(ctx, w.http, callback.PipelineIngestion, request.Settings, &request.PyrisLectureUnit.LectureUnitId)
			err := callback.Execute(ctx, sender, func() (callback.Fields, error) { return w.processor.IngestLecture(ctx, request, sender) })
			finish(err)
		})
	}
}

func (w *Worker) release(key runKey, finished *job) {
	finished.cancel()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.activeJobs[key] == finished {
		delete(w.activeJobs, key)
	}
}
