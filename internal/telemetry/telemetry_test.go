package telemetry

// This file tests what is exported and how an outage is handled.

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
)

// TestLangfuseUsesOnlySafeMetadata protects private data. It also checks that
// the entries of a run are connected and contain the token counts.
func TestLangfuseUsesOnlySafeMetadata(t *testing.T) {
	t.Setenv("SENTRY_DSN", "")
	input := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		public, secret, ok := r.BasicAuth()
		if !ok || public != "test-public" || secret != "test-secret" || r.URL.Path != "/api/public/otel/v1/traces" { // pragma: allowlist secret
			t.Error("wrong collector request")
		}
		data, _ := io.ReadAll(r.Body)
		input <- string(data)
		_, _ = io.WriteString(w, `{"partialSuccess":{}}`)
	}))
	defer server.Close()
	ctx, closeSink := Init(t.Context(), config.Langfuse{Enabled: true, Host: server.URL, PublicKey: "test-public", SecretKey: "test-secret"}, server.Client())
	ctx, finish := StartRun(ctx, "chat", "legacy-credential")
	var parallel sync.WaitGroup
	for range 4 {
		parallel.Go(func() { RecordCall(ctx, "chat.chat", "local-model", time.Now(), 11, 4, nil) })
	}
	parallel.Wait()
	finish(errors.New("sensitive provider output"))
	closeSink()
	select {
	case data := <-input:
		if strings.Contains(data, "legacy-credential") || strings.Contains(data, "sensitive") || strings.Contains(data, "test-secret") {
			t.Fatal("sensitive material exported")
		}
		var received struct {
			ResourceSpans []struct {
				ScopeSpans []struct{ Spans []span }
			}
		}
		if err := json.Unmarshal([]byte(data), &received); err != nil {
			t.Fatal(err)
		}
		spans := received.ResourceSpans[0].ScopeSpans[0].Spans
		if len(spans) != 5 {
			t.Fatalf("%d spans", len(spans))
		}
		attributes := func(exported span) map[string]string {
			result := make(map[string]string)
			for _, attribute := range exported.Attributes {
				result[attribute.Key] = attribute.Value.Text
			}
			return result
		}
		call, root := attributes(spans[0]), attributes(spans[4])
		if len(spans[4].TraceID) != 32 || len(spans[4].ID) != 16 || spans[4].Parent != "" || spans[0].Parent != spans[4].ID || spans[0].TraceID != spans[4].TraceID {
			t.Errorf("spans are not connected: %+v", spans)
		}
		if call["langfuse.observation.type"] != "generation" || call["langfuse.observation.model.name"] != "local-model" ||
			call["langfuse.observation.usage_details"] != `{"input":11,"output":4,"total":15}` {
			t.Errorf("model call: %v", call)
		}
		if root["langfuse.trace.name"] != "chat" || root["langfuse.observation.level"] != "ERROR" || !strings.HasPrefix(root["langfuse.session.id"], "run-") {
			t.Errorf("pipeline: %v", root)
		}
	default:
		t.Fatal("trace not flushed")
	}
}

// TestLangfuseOutageIsLoggedOnce makes sure that operators see why traces are
// missing, but not once per run.
func TestLangfuseOutageIsLoggedOnce(t *testing.T) {
	t.Setenv("SENTRY_DSN", "")
	var log strings.Builder
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(previous)
	replies := []func(http.ResponseWriter){
		func(w http.ResponseWriter) { w.WriteHeader(401) },
		func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"partialSuccess":{"rejectedSpans":"1"}}`) },
		func(w http.ResponseWriter) { _, _ = io.WriteString(w, "<html>Sign in</html>") },
		func(w http.ResponseWriter) {},
		func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"partialSuccess":{"rejectedSpans":2}}`) },
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		replies[0](w)
		replies = replies[1:]
	}))
	defer server.Close()
	ctx, closeSink := Init(t.Context(), config.Langfuse{Enabled: true, Host: server.URL, PublicKey: "test-public", SecretKey: "test-secret"}, server.Client())
	for range len(replies) {
		_, finish := StartRun(ctx, "chat", "run")
		finish(nil)
	}
	closeSink()
	got := log.String()
	if len(replies) != 0 || strings.Count(got, "level=WARN") != 2 || !strings.Contains(got, "HTTP 401") || !strings.Contains(got, "2 spans rejected") ||
		strings.Count(got, "accepts traces again") != 1 || strings.Contains(got, "test-secret") {
		t.Errorf("log:\n%s", got)
	}
}

// TestUnreachableLangfuseHidesTheAddress protects credentials that an operator
// has put into the address.
func TestUnreachableLangfuseHidesTheAddress(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	for _, host := range []string{server.URL + "?token=secret", "http://user:secret@[::1", server.URL + "/secret"} { // pragma: allowlist secret
		sender := &exporter{client: server.Client(), settings: config.Langfuse{Host: host}}
		if err := sender.send(nil); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", host, err)
		}
	}
}

// TestDisabledAndInvalidCollectors makes sure that all functions work without a
// service and with a wrong Sentry address.
func TestDisabledAndInvalidCollectors(t *testing.T) {
	for _, dsn := range []string{"", "invalid-dsn"} {
		t.Setenv("SENTRY_DSN", dsn)
		ctx, closeSink := Init(t.Context(), config.Langfuse{}, http.DefaultClient)
		ctx, finish := StartRun(ctx, "chat", "run")
		RecordCall(ctx, "role", "deployed", time.Now(), 0, 0, nil)
		finish(nil)
		closeSink()
	}
}
