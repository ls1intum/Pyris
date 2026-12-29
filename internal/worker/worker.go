package worker

// This file contains the worker, its timers and the known installations.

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

// installationExpiry is how long an installation is asked for jobs after its
// last announcement.
const installationExpiry = 5 * time.Minute

// Processor indexes one lecture unit. It is an interface, so that the worker
// does not depend on the ingestion and can be tested without it.
type Processor interface {
	// IngestLecture runs until the unit is indexed and returns the fields of
	// the last callback. It must stop soon after ctx has ended.
	IngestLecture(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error)
}

// Worker claims and runs jobs for all known installations.
type Worker struct {
	cfg config.Worker
	// bootID is different after each start. Artemis uses it to recognize a
	// restarted worker whose jobs are lost.
	bootID    string
	registry  *config.FeatureRegistry
	http      *http.Client
	processor Processor
	// queuedReports has one entry for each report that runs or waits.
	queuedReports chan struct{}
	// runningReports has one entry for each report that runs.
	runningReports chan struct{}

	// mu protects all fields below except tasks.
	mu sync.Mutex
	// installations contains the known installations by address.
	installations map[string]installation
	// activeJobs contains the jobs that occupy a slot. Its size never exceeds
	// the capacity.
	activeJobs map[runKey]*job
	// pendingHeartbeats contains the installations that have not answered the
	// last heartbeat yet.
	pendingHeartbeats map[string]bool
	// nextInstallation is the position of the installation that is asked first
	// the next time.
	nextInstallation int
	// tasks contains all goroutines of the worker.
	tasks guard.WaitGroup
	// refusedInstallations contains the addresses that have already been logged
	// as not allowed.
	refusedInstallations map[string]bool
	// outages says for each pair of message and address whether the last
	// request failed.
	outages map[[2]string]bool
}

// installation is an Artemis that has announced itself. The value is copied, so
// a claim that is on its way keeps the key it started with.
type installation struct {
	// baseURL is the address without a slash at the end.
	baseURL string
	// apiKey is the key of the announcement. The worker uses the same one for
	// its requests.
	apiKey   *config.APIKey
	lastSeen time.Time
}

// recordOutcome logs the first of several failures in a row. An Artemis that
// restarts would otherwise fill the log every few seconds. The caller must hold
// mu.
func (w *Worker) recordOutcome(artemis installation, message string, err error) {
	key := [2]string{message, artemis.baseURL}
	if err != nil && !w.outages[key] {
		slog.Warn(message, "upstream", artemis.baseURL, "error", err)
	}
	w.outages[key] = err != nil
}

// New returns a worker that does nothing until [Worker.Run]. bootID has to be
// the one in the health response.
func New(settings config.Worker, bootID string, registry *config.FeatureRegistry, httpClient *http.Client, processor Processor) *Worker {
	return &Worker{cfg: settings, bootID: bootID, registry: registry, http: httpClient, processor: processor, queuedReports: make(chan struct{}, 36), runningReports: make(chan struct{}, 4),
		installations: make(map[string]installation), activeJobs: make(map[runKey]*job), pendingHeartbeats: make(map[string]bool), refusedInstallations: make(map[string]bool), outages: make(map[[2]string]bool)}
}

// RegisterInstallation remembers an installation, or renews its time if it is
// known. announcedURL comes from a request. It is ignored if it is invalid, if
// apiKey does not permit it, or if the operator does not allow the host.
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

// Run claims and runs jobs. It returns when both contexts have ended and all
// jobs have stopped.
//
// accept ends first during a shutdown. No more jobs are claimed then, but the
// heartbeats continue until ctx ends. Artemis would otherwise give a running
// job to somebody else.
func (w *Worker) Run(ctx, accept context.Context) {
	w.tasks.Go(ctx, func() { w.repeat(accept, w.cfg.PollIntervalSeconds, func() { w.claimJobs(ctx, accept) }) })
	w.tasks.Go(ctx, func() { w.repeat(ctx, w.cfg.HeartbeatIntervalSeconds, func() { w.sendHeartbeats(ctx) }) })
	w.tasks.Wait()
}

// repeat calls tick at a fixed interval until ctx ends. A panic in tick only
// ends this one call.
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

// availableInstallations returns the installations to ask for jobs, or nothing
// if no slot is free. Each call begins with another one, because a single long
// queue could otherwise take all slots.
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
	start := w.nextInstallation % len(available)
	w.nextInstallation = (start + 1) % len(available)
	return append(available[start:], available[:start]...)
}

// keyOf returns the key of a lecture unit.
func keyOf(baseURL string, unit api.LectureUnitPageDTO) unitKey {
	return unitKey{baseURL, unit.CourseId, unit.LectureId, unit.LectureUnitId}
}

// post sends a request to the worker interface of an installation and decodes
// the reply into result. It does not repeat the request, because the next tick
// does.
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
