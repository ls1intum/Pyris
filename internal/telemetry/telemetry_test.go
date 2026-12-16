package telemetry

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
)

func TestLangfuseUsesOnlySafeMetadata(t *testing.T) {
	t.Setenv("SENTRY_DSN", "")
	input := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		public, secret, ok := r.BasicAuth()
		if !ok || public != "test-public" || secret != "test-secret" || r.URL.Path != "/api/public/ingestion" { // pragma: allowlist secret
			t.Error("wrong collector request")
		}
		data, _ := io.ReadAll(r.Body)
		input <- string(data)
		w.WriteHeader(207)
		_, _ = io.WriteString(w, `{"successes":[],"errors":[]}`)
	}))
	defer server.Close()
	ctx, closeSink := Init(t.Context(), config.Langfuse{Enabled: true, Host: server.URL, PublicKey: "test-public", SecretKey: "test-secret"}, server.Client())
	ctx, finish := Start(ctx, "chat", "legacy-credential")
	var parallel sync.WaitGroup
	for range 4 {
		parallel.Go(func() { Record(ctx, "chat.chat", "local-model", time.Now(), 11, 4, nil) })
	}
	parallel.Wait()
	finish(errors.New("sensitive provider output"))
	closeSink()
	select {
	case data := <-input:
		if strings.Contains(data, "legacy-credential") || strings.Contains(data, "sensitive") || strings.Contains(data, "test-secret") {
			t.Fatal("sensitive material exported")
		}
		var received struct{ Batch []event }
		if err := json.Unmarshal([]byte(data), &received); err != nil {
			t.Fatal(err)
		}
		if len(received.Batch) != 6 || received.Batch[0].Type != "trace-create" || received.Batch[1].Type != "generation-create" || received.Batch[5].Body["level"] != "ERROR" {
			t.Fatal("missing span, generation or trace")
		}
		if received.Batch[0].Body["id"] != received.Batch[1].Body["traceId"] || received.Batch[1].Body["usageDetails"].(map[string]any)["total"] != float64(15) {
			t.Error("lost usage or trace id")
		}
	default:
		t.Fatal("trace not flushed")
	}
}

func TestDisabledAndInvalidCollectors(t *testing.T) {
	for _, dsn := range []string{"", "invalid-dsn"} {
		t.Setenv("SENTRY_DSN", dsn)
		ctx, closeSink := Init(t.Context(), config.Langfuse{}, http.DefaultClient)
		ctx, finish := Start(ctx, "chat", "run")
		Record(ctx, "role", "deployed", time.Now(), 0, 0, nil)
		finish(nil)
		closeSink()
	}
}

func TestWatchdogNotifiesOpenRunsAndHonorsRestartInterval(t *testing.T) {
	ctx := WithWatchdog(t.Context(), true)
	w := ctx.Value(watchdogKey{}).(*watchdog)
	w.lastRestart = t.TempDir() + "/restart"
	var exits, notified int
	var priorities []string
	w.exit = func(code int) {
		if code != 70 {
			t.Errorf("unexpected exit %d", code)
		}
		exits++
	}
	w.alert = func(message, priority string) { priorities = append(priorities, priority) }
	done := TrackRun(ctx, func() { t.Error("already-closed run notified") })
	done()
	defer TrackRun(ctx, func() { notified++ })()
	w.trip()
	w.trip()
	if exits != 1 || notified != 1 || len(priorities) != 2 || priorities[0] != "-1" || priorities[1] != "1" {
		t.Fatal("incorrect restart policy")
	}
}
