package worker

// This file claims jobs and starts them.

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

// runKey identifies a job. Two installations can use the same run ID.
type runKey struct {
	// installation is the address that announced itself.
	installation string
	// id is the run ID. For older Artemis versions it is the callback token, so
	// it must not be logged.
	id string
}

// unitKey identifies a lecture unit across all installations.
type unitKey struct {
	// baseURL is the address in the settings of the job.
	baseURL   string
	courseID  int
	lectureID int
	id        int
}

// job is a claimed job that occupies a slot.
type job struct {
	// started is false while the job is being checked.
	started bool
	// unit is the lecture unit of the job.
	unit unitKey
	// cancel stops the job.
	cancel context.CancelFunc
}

// claimJobs fills the free slots. Jobs run until ctx ends. No job is claimed
// after accept has ended.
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

// startJobs reserves a slot for each job, checks the jobs and starts them.
//
// All slots are reserved first. Reading a job with a large PDF takes a while,
// and a heartbeat that comes in between must already contain all of them.
//
// A job that cannot be read is reported as failed, so that Artemis does not
// have to wait for the lease to end.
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
		// The header is read separately, and an error is ignored. If another
		// property of the job is broken, the credential for the report is still
		// there, and Artemis can try again before the lease ends.
		var header struct {
			Settings api.PipelineExecutionSettingsDTO `json:"settings"`
			ID       *int                             `json:"lectureUnitId"`
			Unit     struct {
				ID      *int `json:"lectureUnitId"`
				Course  int  `json:"courseId"`
				Lecture int  `json:"lectureId"`
			} `json:"pyrisLectureUnit"`
		}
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
		// Artemis can send more jobs than requested, or a job that already runs
		// here.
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
		// A bytes.Buffer is read without another copy of the PDF.
		request, err := api.Decode[api.IngestionPipelineExecutionDto](bytes.NewBuffer(next.raw))
		if err == nil {
			_, validURL := config.NormalizeBaseURL(request.Settings.ArtemisBaseUrl)
			// The job must belong to the installation that sent it. Its results
			// would otherwise go to a foreign address.
			if !validURL || !artemis.apiKey.Permits(request.Settings.ArtemisBaseUrl) {
				err = errors.New("invalid installation for claimed job")
			}
			if issue := w.registry.ValidateRequest(config.FeatureLectureIngestion, request.Settings); issue != nil {
				err = issue
			}
		}
		if err != nil {
			slog.Warn("Claimed lecture job is invalid", "upstream", artemis.baseURL, "unit", api.Value(next.id), "error", err)
			// The report goes to the installation that announced itself, never
			// to the address in the broken job.
			w.release(next.key, next.job)
			w.reportInvalidJob(ctx, artemis, next.settings, next.id, err)
			continue
		}
		w.mu.Lock()
		if next.ctx.Err() == nil {
			next.job.unit = keyOf(request.Settings.ArtemisBaseUrl, request.PyrisLectureUnit)
			// A newer job for the same unit replaces the running one.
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

// release stops a job and frees its slot. The slot is only freed if it still
// belongs to this job.
func (w *Worker) release(key runKey, finished *job) {
	finished.cancel()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.activeJobs[key] == finished {
		delete(w.activeJobs, key)
	}
}
