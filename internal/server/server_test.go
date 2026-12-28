package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/telemetry"
	"github.com/ls1intum/Pyris/internal/vector"
)

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	t.Setenv("APPLICATION_YML_PATH", "../../integration/application.yml")
	t.Setenv("LLM_CONFIG_PATH", "../../integration/models.yml")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func invoke(t *testing.T, h http.Handler, method, path, key, body string, want int) []byte {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", key)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s returned %d (want %d): %s", path, w.Code, want, w.Body.String())
	}
	return w.Body.Bytes()
}

func TestHTTPBoundary(t *testing.T) {
	cfg := testConfig(t)
	cfg.APIDocsEnabled = false
	h := New(t.Context(), cfg, http.DefaultClient, nil, nil, nil, func(context.Context) error { return errors.New("unavailable") }).Handler()
	for _, test := range []struct {
		path, key string
		status    int
	}{
		{"/openapi.json", "", 404}, {"/docs", "", 404}, {"/redoc", "", 404}, {"/api/v1/health", "", 307},
		{"/api/v1/health/", "", 401}, {"/api/v1/health/", "Bearer fixture", 403}, {"/api/v1/health/", "fixture", 200},
		{"/api/v1/pipelines/CHAT/variants", "limited", 200}, {"/api/v1/pipelines/UNUSED/variants", "fixture", 400},
		{"/api/v1/faq-census?base_url=http://elsewhere.test", "limited", 403}, {"/api/v1/faq-census", "limited", 422},
		{"/api/v1/courses/a/ingestion-census?base_url=http://example.test", "fixture", 422},
		{"/api/v1/courses/1/faqs/4/ingestion-state?base_url=https://other.test", "limited", 403},
		{"/api/v1/health/else", "fixture", 404},
	} {
		value := invoke(t, h, "GET", test.path, test.key, "", test.status)
		if test.status == 200 && test.path == "/api/v1/health/" {
			var health api.IrisHealthResponse
			if json.Unmarshal(value, &health) != nil || !health.IsHealthy || health.BootId == "" || health.Modules["Weaviate Vector Database"].Status != "DEGRADED" {
				t.Fatal("vector outage disabled chat")
			}
		}
	}
	invoke(t, h, "POST", "/api/v1/health/", "fixture", "", 405)
	for _, name := range []string{"chat", "competency-extraction", "rewriting", "inconsistency-check", "global-search", "tutor-suggestion", "autonomous-tutor", "struggle-intervention"} {
		got := invoke(t, h, "POST", "/api/v1/pipelines/"+name+"/run", "fixture", `{"settings":{"authenticationToken":"redact"}}`, 422)
		if bytes.Contains(got, []byte("redact")) {
			t.Error("disclosed run token")
		}
	}
	for _, path := range []string{"lectures/metadata", "lectures/visibility", "lectures/delete", "faqs/ingest", "faqs/delete"} {
		invoke(t, h, "POST", "/api/v1/webhooks/"+path, "fixture", "{}", 422)
	}
}

func TestHealthReportsTheImageVersion(t *testing.T) {
	for _, version := range []string{"v3.10.0", ""} {
		t.Setenv("PYRIS_VERSION", version)
		h := New(t.Context(), testConfig(t), http.DefaultClient, nil, nil, nil, func(context.Context) error { return nil }).Handler()
		var health map[string]any
		if err := json.Unmarshal(invoke(t, h, "GET", "/api/v1/health/", "fixture", "", 200), &health); err != nil {
			t.Fatal(err)
		}
		got, present := health["version"]
		if present != (version != "") || present && got != version {
			t.Errorf("PYRIS_VERSION=%q is reported as %v", version, got)
		}
	}
}

type probeIngestion struct {
	Ingestion
	base string
}

func (p *probeIngestion) FAQExists(_ context.Context, base string, course, id int) (bool, error) {
	p.base = base
	return course == 5000000000 && id == 3, nil
}

func (p *probeIngestion) Visibility(_ context.Context, dto api.LectureUnitVisibilityUpdateDTO) (bool, error) {
	if dto.CourseId == 2 {
		return false, vector.ErrRateLimited
	}
	return dto.CourseId == 1, nil
}

func TestRequestLog(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(telemetry.NewLogger(&log))
	defer slog.SetDefault(previous)
	h := New(t.Context(), testConfig(t), http.DefaultClient, nil, nil, nil, func(context.Context) error { return nil }).Handler()
	for _, test := range []struct {
		method, path, key, body string
		status                  int
		want                    string
	}{
		{"GET", "/api/v1/health/", "fixture", "", 200, ""},
		{"GET", "/", "", "", 404, ""},
		{"GET", "/api/v1/health/", "unknown-secret", "", 403, "Permission denied"},
		{"POST", "/api/v1/pipelines/chat/run", "fixture", `{"settings":{"authenticationToken":"run-secret"}}`, 422, "Field required"},
	} {
		log.Reset()
		invoke(t, h, test.method, test.path, test.key, test.body, test.status)
		line := log.String()
		if test.want == "" {
			if line != "" {
				t.Errorf("harmless request is logged: %s", line)
			}
			continue
		}
		if !strings.Contains(line, test.want) || !strings.Contains(line, fmt.Sprintf("path=%s status=%d", test.path, test.status)) || strings.Contains(line, "secret") {
			t.Errorf("unexpected request log: %s", line)
		}
	}
}

func TestInstallationURLDecodedOnce(t *testing.T) {
	cfg := testConfig(t)
	probe := &probeIngestion{}
	h := New(t.Context(), cfg, http.DefaultClient, nil, probe, nil, nil).Handler()
	base := "https://example.test/school%2Fcampus"
	result := invoke(t, h, "GET", "/api/v1/courses/5000000000/faqs/3/ingestion-state?base_url="+url.QueryEscape(base), "fixture", "", 200)
	if probe.base != base || string(result) != `{"state":"DONE"}` {
		t.Fatalf("incorrect base URL or state: %q, %s", probe.base, result)
	}
	legacyBase := "https://example.test/school%2Fcampus+staff"
	legacyPath := "/api/v1/courses/5000000000/faqs/3/ingestion-state?base_url=" + url.QueryEscape(url.QueryEscape(legacyBase))
	invoke(t, h, "GET", legacyPath, "fixture", "", 200)
	if probe.base != legacyBase {
		t.Fatalf("legacy installation identity changed: %q", probe.base)
	}
	invoke(t, h, "GET", legacyPath, "limited", "", 403)
	for _, pair := range []struct {
		id     string
		status int
	}{{"1", 202}, {"2", 503}, {"3", 404}} {
		invoke(t, h, "POST", "/api/v1/webhooks/lectures/visibility", "fixture", `{"courseId":`+pair.id+`,"lectureId":8,"lectureUnitId":11,"baseUrl":"https://example.test"}`, pair.status)
	}
	if !bytes.Contains(invoke(t, h, "GET", "/openapi.json", "", "", 200), []byte("installationKey")) {
		t.Error("missing authorization scheme")
	}
	for _, path := range []string{"/docs", "/redoc"} {
		invoke(t, h, "GET", path, "", "", 200)
	}
}

type probeTutor struct {
	Tutor
	started, release chan struct{}
	count            atomic.Int32
}

func (p *probeTutor) Chat(ctx context.Context, dto api.ChatPipelineExecutionDTO, event string, cb callback.Reporter) (callback.Fields, error) {
	p.count.Add(1)
	close(p.started)
	select {
	case <-p.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return callback.Fields{"result": event}, nil
}

func TestRunOutlivesIncomingRequest(t *testing.T) {
	cfg := testConfig(t)
	reply := make(chan string, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer job" || r.URL.Path != "/api/iris/internal/pipelines/chat/runs/run-1/status" {
			t.Error("bad job authorization")
		}
		data, _ := io.ReadAll(r.Body)
		reply <- string(data)
	}))
	defer target.Close()
	p := &probeTutor{started: make(chan struct{}), release: make(chan struct{})}
	s := New(t.Context(), cfg, target.Client(), p, nil, nil, nil)
	h := s.Handler()
	body := `{"settings":{"authenticationToken":"job","runId":"run-1","artemisBaseUrl":"` + target.URL + `"},"chatMode":"COURSE_CHAT","user":{"id":4},"course":{"id":5}}`
	path := "/api/v1/pipelines/chat/run?event=build%20failed%2Btest"
	invoke(t, h, "POST", path, "limited", body, 403)
	result := invoke(t, h, "POST", path, "fixture", body, 202)
	if string(result) != "null" {
		t.Fatal("incorrect 202 body")
	}
	select {
	case <-p.started:
	case <-time.After(5 * time.Second):
		t.Fatal("async pipeline not started")
	}
	close(p.release)
	s.Drain()
	if p.count.Load() != 1 || len(reply) != 1 || !strings.Contains(<-reply, `"result":"build failed+test"`) {
		t.Fatal("lost event or callback")
	}
}

func BenchmarkAuthenticatedVariants(b *testing.B) {
	cfg := config.Defaults()
	cfg.APIKeys = []config.APIKey{{Token: "test"}}
	h := New(b.Context(), &cfg, http.DefaultClient, nil, nil, nil, nil).Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pipelines/CHAT/variants", nil)
	req.Header.Set("Authorization", "test")
	b.ReportAllocs()
	for b.Loop() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			b.Fatal(w.Code)
		}
	}
}

func TestRestartReportsInFlightRunOnceWhenWatchdogIsDisabled(t *testing.T) {
	cfg := testConfig(t)
	ctx, cancel := context.WithCancel(telemetry.WithWatchdog(t.Context(), false))
	defer cancel()
	frames := make(chan string, 2)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		frames <- string(data)
	}))
	defer target.Close()
	p := &probeTutor{started: make(chan struct{}), release: make(chan struct{})}
	s := New(ctx, cfg, target.Client(), p, nil, nil, nil)
	body := `{"settings":{"authenticationToken":"job","runId":"run-2","artemisBaseUrl":"` + target.URL + `"},"chatMode":"COURSE_CHAT","user":{"id":4},"course":{"id":5}}`
	invoke(t, s.Handler(), "POST", "/api/v1/pipelines/chat/run", "fixture", body, 202)
	select {
	case <-p.started:
	case <-time.After(5 * time.Second):
		t.Fatal("no active run")
	}
	telemetry.NotifyRestart(ctx)
	close(p.release)
	s.Drain()
	if len(frames) != 1 {
		t.Fatalf("expected one terminal update, got %d", len(frames))
	}
	frame := <-frames
	if !strings.Contains(frame, `"runState":"FAILED"`) || !strings.Contains(frame, `"code":"restart"`) {
		t.Fatalf("wrong terminal callback %s", frame)
	}
}

func TestGlobalSearchNeverFallsBackToCloudWhenLocalIsDisabled(t *testing.T) {
	cfg := testConfig(t)
	cfg.LocalLLMEnabled = false
	h := New(t.Context(), cfg, http.DefaultClient, nil, nil, nil, nil).Handler()
	result := invoke(t, h, "POST", "/api/v1/pipelines/global-search/run", "limited", `{"query":"How do stacks work?","settings":{"artemisBaseUrl":"http://parity:19091","authenticationToken":"hidden","selection":"LOCAL_AI"}}`, 400)
	if !bytes.Contains(result, []byte("local_llm_disabled")) || bytes.Contains(result, []byte("hidden")) {
		t.Fatal("unsafe local selection rejection")
	}
	result = invoke(t, h, "POST", "/api/v1/search/lectures", "limited", `{"query":"How do stacks work?","artemisBaseUrl":"http://parity:19091","selection":"LOCAL_AI"}`, 400)
	if !bytes.Contains(result, []byte("local_llm_disabled")) {
		t.Fatal("synchronous search accepted local mode when disabled")
	}
	invoke(t, h, "POST", "/api/v1/search/lectures", "limited", `{"query":"test","artemisBaseUrl":"http://parity:19091","selection":"NO_AI"}`, 422)
}
