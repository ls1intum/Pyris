// Package worker pulls lecture jobs and renews their leases on each
// authenticated Artemis installation discovered through the health endpoint.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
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

func identity(base string, dto api.LectureUnitPageDTO) unit {
	return unit{base, dto.CourseId, dto.LectureId, dto.LectureUnitId}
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
