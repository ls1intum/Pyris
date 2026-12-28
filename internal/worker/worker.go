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

const installationExpiry = 5 * time.Minute

type Processor interface {
	IngestLecture(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error)
}

type Worker struct {
	cfg            config.Worker
	bootID         string
	registry       *config.FeatureRegistry
	http           *http.Client
	processor      Processor
	queuedReports  chan struct{}
	runningReports chan struct{}

	mu                   sync.Mutex
	installations        map[string]installation
	activeJobs           map[runKey]*job
	pendingHeartbeats    map[string]bool
	nextInstallation     int
	tasks                guard.WaitGroup
	refusedInstallations map[string]bool
	outages              map[[2]string]bool // by message and upstream
}

type installation struct {
	baseURL  string
	apiKey   *config.APIKey
	lastSeen time.Time
}

// outage logs the first of several failures in a row, because an Artemis that
// restarts fails every few seconds. The caller holds the lock of the worker.
func (w *Worker) recordOutcome(artemis installation, message string, err error) {
	key := [2]string{message, artemis.baseURL}
	if err != nil && !w.outages[key] {
		slog.Warn(message, "upstream", artemis.baseURL, "error", err)
	}
	w.outages[key] = err != nil
}

func New(settings config.Worker, bootID string, registry *config.FeatureRegistry, httpClient *http.Client, processor Processor) *Worker {
	return &Worker{cfg: settings, bootID: bootID, registry: registry, http: httpClient, processor: processor, queuedReports: make(chan struct{}, 36), runningReports: make(chan struct{}, 4),
		installations: make(map[string]installation), activeJobs: make(map[runKey]*job), pendingHeartbeats: make(map[string]bool), refusedInstallations: make(map[string]bool), outages: make(map[[2]string]bool)}
}

func (w *Worker) RegisterInstallation(announcedURL string, apiKey *config.APIKey) {
	baseURL := strings.TrimRight(announcedURL, "/")
	if _, ok := config.NormalizeBaseURL(baseURL); !ok || !apiKey.Permits(baseURL) {
		return
	}
	parsed, _ := url.Parse(baseURL)
	allowed := w.cfg.AllowedUpstreamHosts
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(allowed) > 0 && !slices.ContainsFunc(allowed, func(host string) bool { return strings.EqualFold(host, parsed.Hostname()) }) {
		if !w.refusedInstallations[baseURL] {
			w.refusedInstallations[baseURL] = true
			slog.Warn("Artemis is not in allowed_upstream_hosts, so its lectures are not processed", "upstream", baseURL)
		}
		return
	}
	if _, known := w.installations[baseURL]; !known {
		slog.Info("Lecture worker serves Artemis", "upstream", baseURL)
	}
	w.installations[baseURL] = installation{baseURL, apiKey, time.Now()}
}

// Run claims jobs until accept ends. Heartbeats go on until ctx ends, so that
// Artemis does not hand out a running job again during a shutdown.
func (w *Worker) Run(ctx, accept context.Context) {
	w.tasks.Go(ctx, func() { w.repeat(accept, w.cfg.PollIntervalSeconds, func() { w.claimJobs(ctx, accept) }) })
	w.tasks.Go(ctx, func() { w.repeat(ctx, w.cfg.HeartbeatIntervalSeconds, func() { w.sendHeartbeats(ctx) }) })
	w.tasks.Wait()
}

func (w *Worker) repeat(ctx context.Context, seconds float64, tick func()) {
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

func (w *Worker) availableInstallations() []installation {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.activeJobs) >= w.cfg.Capacity {
		return nil
	}
	var available []installation
	for _, baseURL := range slices.Sorted(maps.Keys(w.installations)) {
		known := w.installations[baseURL]
		if time.Since(known.lastSeen) <= installationExpiry {
			available = append(available, known)
		}
	}
	if len(available) == 0 {
		return nil
	}
	// Cycle the starting installation to avoid starvation when one queue
	// can fill every worker slot.
	start := w.nextInstallation % len(available)
	w.nextInstallation = (start + 1) % len(available)
	return append(available[start:], available[:start]...)
}

func keyOf(baseURL string, unit api.LectureUnitPageDTO) unitKey {
	return unitKey{baseURL, unit.CourseId, unit.LectureId, unit.LectureUnitId}
}

func (w *Worker) post(parent context.Context, artemis installation, action string, body, result any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, artemis.baseURL+"/api/iris/internal/ingestion/worker/"+action, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", artemis.apiKey.Token)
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
