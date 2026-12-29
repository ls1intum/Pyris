package worker

// This file tests the worker with small Artemis servers.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
)

// processorFunc is a function that takes the place of the ingestion.
type processorFunc func(context.Context, api.IngestionPipelineExecutionDto, callback.Reporter) (callback.Fields, error)

// IngestLecture calls the function.
func (fn processorFunc) IngestLecture(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
	return fn(ctx, request, reporter)
}

// testWorker returns a worker with short intervals. It uses the configuration
// of the integration tests.
func testWorker(t *testing.T, process processorFunc) *Worker {
	t.Helper()
	t.Setenv("APPLICATION_YML_PATH", "../../integration/application.yml")
	t.Setenv("LLM_CONFIG_PATH", "../../integration/models.yml")
	settings, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	settings.IngestionWorker.AllowedUpstreamHosts = []string{"127.0.0.1"}
	settings.IngestionWorker.PollIntervalSeconds = .02
	settings.IngestionWorker.HeartbeatIntervalSeconds = .01
	return New(settings.IngestionWorker, "boot", settings.CheckFeatures(), http.DefaultClient, process)
}

// rawJob returns a job as Artemis sends it.
func rawJob(base, id string, unit int) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"settings":{"artemisBaseUrl":%q,"authenticationToken":"job-token","runId":%q},"pyrisLectureUnit":{"lectureUnitId":%d,"lectureId":2,"courseId":1}}`, base, id, unit))
}

// receive waits for a value and fails the test after 4 seconds.
func receive[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case got := <-channel:
		return got
	case <-time.After(4 * time.Second):
		t.Fatal("worker timed out")
		var zero T
		return zero
	}
}

// TestClaimHeartbeatAndRevocation protects the life of a job: the number of
// slots, the lease of every running job, and the two ways in which Artemis can
// stop one.
func TestClaimHeartbeatAndRevocation(t *testing.T) {
	started := make(chan string, 2)
	canceled := make(chan string, 2)
	seenHeartbeat := make(chan struct{}, 1)
	worker := testWorker(t, func(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
		id := callback.RunID(request.Settings)
		started <- id
		<-ctx.Done()
		canceled <- id
		return nil, ctx.Err()
	})
	var claimed atomic.Bool
	var revoke atomic.Bool
	artemis := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "announced" {
			t.Error("wrong worker credentials")
			response.WriteHeader(403)
			return
		}
		var payload struct {
			BootID                        string
			MaxJobs                       int
			ActiveRunIDs, ActiveJobTokens []string
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.BootID != "boot" {
			t.Error("missing boot id")
		}
		switch r.URL.Path {
		case "/api/iris/internal/ingestion/worker/claim":
			if !claimed.Swap(true) {
				if payload.MaxJobs != 2 {
					t.Error("wrong free capacity")
				}
				base := "http://" + r.Host
				_ = json.NewEncoder(response).Encode(map[string]any{"jobs": []json.RawMessage{rawJob(base, "one", 3), rawJob(base, "two", 4), rawJob(base, "overflow", 5)}})
			} else {
				_, _ = response.Write([]byte(`{"jobs":[]}`))
			}
		case "/api/iris/internal/ingestion/worker/heartbeat":
			if !reflect.DeepEqual(payload.ActiveJobTokens, payload.ActiveRunIDs) {
				t.Error("missing legacy compatibility")
			}
			if slices.Equal(payload.ActiveRunIDs, []string{"one", "two"}) {
				select {
				case seenHeartbeat <- struct{}{}:
				default:
				}
			}
			if revoke.Load() {
				_, _ = response.Write([]byte(`{"revokedJobTokens":["one"]}`))
			} else {
				_, _ = response.Write([]byte(`{}`))
			}
		default:
			t.Errorf("unexpected worker action %s", r.URL.Path)
		}
	}))
	defer artemis.Close()
	worker.RegisterInstallation(artemis.URL+"/", &config.APIKey{Token: "announced", AllowedBaseURLs: []string{artemis.URL}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan bool, 1)
	go func() { worker.Run(ctx, ctx); done <- true }()
	ids := []string{receive(t, started), receive(t, started)}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"one", "two"}) {
		t.Fatalf("capacity violated: %v", ids)
	}
	receive(t, seenHeartbeat)
	revoke.Store(true)
	if receive(t, canceled) != "one" {
		t.Error("revoked wrong job")
	}
	worker.CancelUnits(artemis.URL, []api.LectureUnitPageDTO{{CourseId: 1, LectureId: 2, LectureUnitId: 4}})
	if receive(t, canceled) != "two" {
		t.Error("deletion did not stop active job")
	}
	cancel()
	receive(t, done)
	if len(worker.activeJobs) != 0 {
		t.Fatal("worker retained lease after cancellation")
	}
}

// TestShutdownStopsClaimsBeforeHeartbeats protects jobs during a restart. The
// restart waits for open chats. A job that is claimed in this time would end
// unfinished and use up one of its attempts in Artemis.
func TestShutdownStopsClaimsBeforeHeartbeats(t *testing.T) {
	var closing atomic.Bool
	var late atomic.Int32
	claims, heartbeats := make(chan bool, 1), make(chan bool, 1)
	signal := func(channel chan bool) {
		select {
		case channel <- true:
		default:
		}
	}
	artemis := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/heartbeat") {
			signal(heartbeats)
		} else if closing.Load() {
			late.Add(1)
		} else {
			signal(claims)
		}
		_, _ = response.Write([]byte(`{"jobs":[]}`))
	}))
	defer artemis.Close()
	worker := testWorker(t, nil)
	worker.RegisterInstallation(artemis.URL, &config.APIKey{Token: "key"})
	ctx, cancel := context.WithCancel(t.Context())
	accept, stop := context.WithCancel(ctx)
	done := make(chan bool, 1)
	go func() { worker.Run(ctx, accept); done <- true }()
	receive(t, claims)
	stop()
	// One claim can already be on its way.
	time.Sleep(50 * time.Millisecond)
	closing.Store(true)
	for range 8 {
		receive(t, heartbeats)
		time.Sleep(10 * time.Millisecond)
	}
	if late.Load() != 0 {
		t.Errorf("%d claims after shutdown", late.Load())
	}
	cancel()
	receive(t, done)
}

// TestAnnouncementScopeRotationAndExpiry protects which installations are
// served: only valid and allowed ones, each in turn, and only as long as they
// announce themselves.
func TestAnnouncementScopeRotationAndExpiry(t *testing.T) {
	worker := testWorker(t, nil)
	key := &config.APIKey{Token: "key"}
	for _, url := range []string{"http://127.0.0.1:42/", "http://127.0.0.1:24", "http://unknown", "http://127.0.0.1:42?query=1", "https://user@127.0.0.1", "file:///tmp"} {
		worker.RegisterInstallation(url, key)
	}
	worker.RegisterInstallation("http://127.0.0.1:16", &config.APIKey{Token: "no", AllowedBaseURLs: []string{"https://example.test"}})
	first, second := worker.availableInstallations(), worker.availableInstallations()
	if len(first) != 2 || len(second) != 2 || first[0] == second[0] {
		t.Fatalf("expected two rotating installations, got %d", len(first))
	}
	worker.RegisterInstallation(first[0].baseURL, &config.APIKey{Token: "new"})
	if worker.installations[first[0].baseURL].apiKey.Token != "new" || first[0].apiKey.Token != "key" {
		t.Fatal("a rotated key must not affect in-flight claims")
	}
	for _, stale := range first {
		stale.lastSeen = time.Now().Add(-installationExpiry - time.Minute)
		worker.installations[stale.baseURL] = stale
	}
	if len(worker.availableInstallations()) != 0 {
		t.Fatal("stale registration")
	}
	worker.sendHeartbeats(t.Context())
	if len(worker.installations) != 0 {
		t.Error("idle stale upstream not evicted")
	}
}

// TestOutageIsLoggedOnce protects the log during an outage of Artemis.
func TestOutageIsLoggedOnce(t *testing.T) {
	var log strings.Builder
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(previous)
	var down atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			response.WriteHeader(http.StatusBadGateway)
		}
		_, _ = io.WriteString(response, `{"jobs":[]}`)
	}))
	defer server.Close()
	worker := testWorker(t, nil)
	worker.RegisterInstallation(server.URL, &config.APIKey{Token: "key"})
	for _, state := range []bool{true, true, false, true, true} {
		down.Store(state)
		worker.claimJobs(t.Context(), t.Context())
	}
	if got := log.String(); strings.Count(got, "Artemis claim request failed") != 2 || !strings.Contains(got, "HTTP 502") {
		t.Errorf("log:\n%s", got)
	}
}

// TestInvalidClaimFailsOnlyAtAnnouncingInstance makes sure that a job with a
// foreign address is refused, that the foreign address is not contacted, and
// that the other jobs of the same reply still run.
func TestInvalidClaimFailsOnlyAtAnnouncingInstance(t *testing.T) {
	var calls atomic.Int32
	var reports atomic.Int32
	worker := testWorker(t, func(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
		calls.Add(1)
		return nil, nil
	})
	target := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, r *http.Request) { t.Error("claim escaped installation") }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer job-token" {
			t.Error("wrong callback credential")
		}
		var body struct {
			RunState string
			ID       int
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if strings.Contains(r.URL.Path, "/good/") && body.RunState != "FINISHED" || strings.Contains(r.URL.Path, "/bad/") && body.RunState != "FAILED" {
			t.Error("wrong result")
		}
		reports.Add(1)
	}))
	defer source.Close()
	artemis := installation{baseURL: source.URL, apiKey: &config.APIKey{Token: "key", AllowedBaseURLs: []string{source.URL}}}
	worker.startJobs(t.Context(), artemis, []json.RawMessage{rawJob(target.URL, "bad", 9), rawJob(source.URL, "good", 8), json.RawMessage(`{}`)})
	worker.tasks.Wait()
	if calls.Load() != 1 || reports.Load() != 2 || len(worker.activeJobs) != 0 {
		t.Fatal("bad job prevented valid sibling from completing")
	}
}

// TestNewerClaimSupersedesOnlyMatchingUnit makes sure that a newer job stops
// the older one for the same unit, but not a job of another installation with
// the same IDs.
func TestNewerClaimSupersedesOnlyMatchingUnit(t *testing.T) {
	started, canceled := make(chan string, 4), make(chan string, 4)
	worker := testWorker(t, func(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
		started <- callback.RunID(request.Settings)
		<-ctx.Done()
		canceled <- callback.RunID(request.Settings)
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	worker.cfg.Capacity = 3
	for _, item := range []struct{ host, id string }{{"a", "same"}, {"b", "same"}, {"a", "new"}} {
		artemis := installation{baseURL: "http://" + item.host, apiKey: &config.APIKey{Token: "test"}}
		worker.startJobs(ctx, artemis, []json.RawMessage{rawJob(artemis.baseURL, item.id, 1)})
		if receive(t, started) != item.id {
			t.Error("wrong job started")
		}
	}
	if receive(t, canceled) != "same" {
		t.Error("supersession failed")
	}
	worker.mu.Lock()
	_, hasOther := worker.activeJobs[runKey{"http://b", "same"}]
	worker.mu.Unlock()
	if !hasOther {
		t.Error("revocation crossed instances")
	}
	cancel()
	worker.tasks.Wait()
}
