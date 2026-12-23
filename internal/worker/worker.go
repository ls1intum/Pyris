// Package worker pulls lecture jobs and renews their leases on each
// authenticated Artemis installation discovered through the health endpoint.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/telemetry"
)

const expiry = 5 * time.Minute

type Processor interface {
	Lecture(context.Context, api.IngestionPipelineExecutionDto, callback.Reporter) (callback.Fields, error)
}

type Worker struct {
	cfg       config.Worker
	boot      string
	registry  *config.Registry
	http      *http.Client
	processor Processor
	reports   chan struct{}
	reporting chan struct{}

	mu        sync.Mutex
	upstreams map[string]upstream
	active    map[run]*job
	beating   map[string]bool
	rotation  int
	tasks     guard.WaitGroup
	refused   map[string]bool
	failing   map[[2]string]bool // by message and upstream
}

type upstream struct {
	base string
	key  *config.APIKey
	seen time.Time
}

// outage logs the first of several failures in a row, because an Artemis that
// restarts fails every few seconds. The caller holds the lock of the worker.
func (w *Worker) outage(up upstream, message string, err error) {
	k := [2]string{message, up.base}
	if err != nil && !w.failing[k] {
		slog.Warn(message, "upstream", up.base, "error", err)
	}
	w.failing[k] = err != nil
}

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

func New(cfg config.Worker, boot string, registry *config.Registry, client *http.Client, p Processor) *Worker {
	return &Worker{cfg: cfg, boot: boot, registry: registry, http: client, processor: p, reports: make(chan struct{}, 36), reporting: make(chan struct{}, 4),
		upstreams: make(map[string]upstream), active: make(map[run]*job), beating: make(map[string]bool), refused: make(map[string]bool), failing: make(map[[2]string]bool)}
}

func (w *Worker) Register(raw string, key *config.APIKey) {
	base := strings.TrimRight(raw, "/")
	if _, ok := config.NormalizeBaseURL(base); !ok || !key.Permits(base) {
		return
	}
	u, _ := url.Parse(base)
	allowed := w.cfg.AllowedUpstreamHosts
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(allowed) > 0 && !slices.ContainsFunc(allowed, func(host string) bool { return strings.EqualFold(host, u.Hostname()) }) {
		if !w.refused[base] {
			w.refused[base] = true
			slog.Warn("Artemis is not in allowed_upstream_hosts, so its lectures are not processed", "upstream", base)
		}
		return
	}
	if _, known := w.upstreams[base]; !known {
		slog.Info("Lecture worker serves Artemis", "upstream", base)
	}
	w.upstreams[base] = upstream{base, key, time.Now()}
}

// Run claims jobs until accept ends. Heartbeats go on until ctx ends, so that
// Artemis does not hand out a running job again during a shutdown.
func (w *Worker) Run(ctx, accept context.Context) {
	w.tasks.Go(ctx, func() { w.loop(accept, w.cfg.PollIntervalSeconds, func() { w.claim(ctx, accept) }) })
	w.tasks.Go(ctx, func() { w.loop(ctx, w.cfg.HeartbeatIntervalSeconds, func() { w.heartbeat(ctx) }) })
	w.tasks.Wait()
}

func (w *Worker) loop(ctx context.Context, seconds float64, tick func()) {
	ticker := time.NewTicker(time.Duration(seconds * float64(time.Second)))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			guard.Do(ctx, tick)
		}
	}
}

func (w *Worker) fresh() []upstream {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.active) >= w.cfg.Capacity {
		return nil
	}
	var fresh []upstream
	for _, key := range slices.Sorted(maps.Keys(w.upstreams)) {
		u := w.upstreams[key]
		if time.Since(u.seen) <= expiry {
			fresh = append(fresh, u)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	// Cycle the starting installation to avoid starvation when one queue
	// can fill every worker slot.
	start := w.rotation % len(fresh)
	w.rotation = (start + 1) % len(fresh)
	return append(fresh[start:], fresh[:start]...)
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

func identity(base string, dto api.LectureUnitPageDTO) unit {
	return unit{base, dto.CourseId, dto.LectureId, dto.LectureUnitId}
}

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

func (w *Worker) post(parent context.Context, up upstream, action string, body, result any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, up.base+"/api/iris/internal/ingestion/worker/"+action, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", up.key.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("worker request rejected with HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(result)
}
