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

type run struct {
	upstream string
	id       string
}

type unit struct {
	base                string
	course, lecture, id int
}

type job struct {
	started bool
	unit    unit
	cancel  context.CancelFunc
}

func (w *Worker) claim(ctx, accept context.Context) {
	for _, up := range w.fresh() {
		w.mu.Lock()
		slots := w.cfg.Capacity - len(w.active)
		w.mu.Unlock()
		if slots <= 0 || accept.Err() != nil {
			return
		}
		var response struct {
			Jobs []json.RawMessage `json:"jobs"`
		}
		request := map[string]any{"bootId": w.boot, "maxJobs": slots}
		err := w.post(accept, up, "claim", request, &response, 30*time.Second)
		if accept.Err() == nil {
			w.mu.Lock()
			w.outage(up, "Artemis claim request failed", err)
			w.mu.Unlock()
		}
		if err != nil {
			continue
		}
		w.reserve(ctx, up, response.Jobs[:min(slots, len(response.Jobs))])
	}
}

// Reserve the whole batch before starting expensive PDF decoding. The
// heartbeat loop can renew or revoke all leases while jobs are starting.
func (w *Worker) reserve(ctx context.Context, up upstream, rawJobs []json.RawMessage) {
	type pending struct {
		ctx      context.Context
		key      run
		job      *job
		settings api.PipelineExecutionSettingsDTO
		id       *int
		raw      json.RawMessage
	}
	var batch []pending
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
			slog.Warn("Claimed lecture job has no callback token", "upstream", up.base)
			continue
		}
		key := run{up.base, callback.RunID(header.Settings)}
		id := header.Unit.ID
		if id == nil {
			id = header.ID
		}
		jobCtx, cancel := context.WithCancel(ctx)
		j := &job{unit: unit{header.Settings.ArtemisBaseUrl, header.Unit.Course, header.Unit.Lecture, api.Value(id)}, cancel: cancel}
		batch = append(batch, pending{jobCtx, key, j, header.Settings, id, raw})
	}
	w.mu.Lock()
	for _, p := range batch {
		if _, exists := w.active[p.key]; exists || len(w.active) >= w.cfg.Capacity {
			p.job.cancel()
			continue
		}
		w.active[p.key] = p.job
	}
	w.mu.Unlock()
	for _, p := range batch {
		if p.ctx.Err() != nil {
			w.release(p.key, p.job)
			continue
		}
		// jsontext reads a bytes.Buffer directly. Each job already
		// owns its raw bytes, including any base64 slide attachment.
		dto, err := api.Decode[api.IngestionPipelineExecutionDto](bytes.NewBuffer(p.raw))
		if err == nil {
			_, validURL := config.NormalizeBaseURL(dto.Settings.ArtemisBaseUrl)
			if !validURL || !up.key.Permits(dto.Settings.ArtemisBaseUrl) {
				err = errors.New("invalid installation for claimed job")
			}
			if issue := w.registry.Validate(config.Lecture, dto.Settings); issue != nil {
				err = issue
			}
		}
		if err != nil {
			slog.Warn("Claimed lecture job is invalid", "upstream", up.base, "unit", api.Value(p.id), "error", err)
			// Only report malformed jobs back to the authenticated upstream,
			// never to an unvalidated URL in a broken response.
			w.release(p.key, p.job)
			w.report(ctx, up, p.settings, p.id, err)
			continue
		}
		w.mu.Lock()
		if p.ctx.Err() == nil {
			p.job.unit = identity(dto.Settings.ArtemisBaseUrl, dto.PyrisLectureUnit)
			for key, other := range w.active {
				if key != p.key && other.unit == p.job.unit && other.started {
					other.cancel()
				}
			}
			p.job.started = true
		}
		w.mu.Unlock()
		w.tasks.Go(ctx, func() {
			defer w.release(p.key, p.job)
			if p.ctx.Err() != nil {
				return
			}
			ctx, finish := telemetry.Start(p.ctx, callback.Ingestion, callback.RunID(dto.Settings))
			cb := callback.New(ctx, w.http, callback.Ingestion, dto.Settings, &dto.PyrisLectureUnit.LectureUnitId)
			err := callback.Execute(ctx, cb, func() (callback.Fields, error) { return w.processor.Lecture(ctx, dto, cb) })
			finish(err)
		})
	}
}

func (w *Worker) release(key run, j *job) {
	j.cancel()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active[key] == j {
		delete(w.active, key)
	}
}
