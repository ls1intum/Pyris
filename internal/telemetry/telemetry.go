// Package telemetry exports pipeline and model timing without serializing
// requests, source material, provider output, URLs or exception text.
package telemetry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
)

type key struct{}

type exporter struct {
	settings config.Langfuse
	client   *http.Client
	sentry   *sentry.Client
	env      string
	queue    chan []event
	done     chan struct{}
}

type event struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Timestamp time.Time      `json:"timestamp"`
	Body      map[string]any `json:"body"`
}

type trace struct {
	exporter *exporter
	id       string
	mu       sync.Mutex
	events   []event
}

func enabled(name string) bool { v, _ := strconv.ParseBool(os.Getenv(name)); return v }

// Init returns a process context and a shutdown hook. An optional collector
// being unreachable must never hold up a callback or the incoming HTTP request.
func Init(parent context.Context, settings config.Langfuse, client *http.Client) (context.Context, func()) {
	env := os.Getenv("SENTRY_ENVIRONMENT")
	if env == "" {
		env = "development"
	}
	e := &exporter{client: client, env: env, settings: settings}
	if dsn := strings.TrimSpace(os.Getenv("SENTRY_DSN")); dsn != "" {
		rate := 1.0
		if env == "staging" {
			rate = .01
		}
		server := os.Getenv("SENTRY_SERVER_NAME")
		if server == "" {
			server = "localhost"
		}
		var err error
		e.sentry, err = sentry.NewClient(sentry.ClientOptions{
			Dsn: dsn, Environment: env, ServerName: server, Release: os.Getenv("SENTRY_RELEASE"),
			EnableTracing: enabled("SENTRY_ENABLE_TRACING"), TracesSampleRate: rate,
			AttachStacktrace: enabled("SENTRY_ATTACH_STACKTRACE"), SendDefaultPII: false,
		})
		if err != nil {
			slog.Warn("Sentry configuration is invalid")
		}
	}
	if settings.Enabled {
		e.queue = make(chan []event, 128)
		e.done = make(chan struct{})
		go guard.Do(parent, e.publish)
	}
	if e.sentry == nil && e.queue == nil {
		return parent, func() {}
	}
	return context.WithValue(parent, key{}, &trace{exporter: e}), func() {
		if e.sentry != nil {
			e.sentry.Flush(2 * time.Second)
			e.sentry.Close()
		}
		if e.queue != nil {
			close(e.queue)
			select {
			case <-e.done:
			case <-time.After(3 * time.Second):
			}
		}
	}
}

// Start associates model calls with their pipeline. Even valid UUIDs were
// authentication tokens on older Artemis releases, so no raw run ID leaves
// the process. A digest lets operators correlate retries of a single run.
func Start(ctx context.Context, name, run string) (context.Context, func(error)) {
	attrs := []slog.Attr{slog.String("pipeline", name)}
	if run != "" {
		digest := sha256.Sum256([]byte(run))
		run = "run-" + hex.EncodeToString(digest[:12])
		attrs = append(attrs, slog.String("run", run))
	}
	ctx = context.WithValue(ctx, logKey{}, attrs)
	root, _ := ctx.Value(key{}).(*trace)
	if root == nil {
		return ctx, func(error) {}
	}
	e := root.exporter
	t := &trace{exporter: e, id: uuid.NewString()}
	ctx = context.WithValue(ctx, key{}, t)
	begin := time.Now().UTC()
	var hub *sentry.Hub
	var transaction *sentry.Span
	if e.sentry != nil {
		hub = sentry.NewHub(e.sentry, sentry.NewScope())
		// The service log has the cause under the same run digest.
		hub.Scope().SetTag("run", run)
		ctx = sentry.SetHubOnContext(ctx, hub)
		if e.sentry.Options().EnableTracing {
			transaction = sentry.StartTransaction(ctx, name, sentry.WithOpName("pyris.pipeline"))
			ctx = transaction.Context()
		}
	}
	if e.queue != nil {
		body := map[string]any{"id": t.id, "name": name, "timestamp": begin, "environment": e.env}
		if run != "" {
			body["sessionId"] = run
		}
		t.events = append(t.events, event{uuid.NewString(), "trace-create", begin, body})
	}
	return ctx, func(err error) {
		if hub != nil && err != nil && ctx.Err() == nil {
			hub.CaptureMessage("Pyris " + name + " failed")
		}
		if transaction != nil {
			if err != nil {
				transaction.Status = sentry.SpanStatusInternalError
			}
			transaction.Finish()
		}
		if e.queue != nil {
			Record(ctx, name, "", begin, 0, 0, err)
			t.mu.Lock()
			batch := t.events
			t.events = nil
			t.mu.Unlock()
			select {
			case e.queue <- batch:
			default:
				slog.Warn("Langfuse queue full, dropping a trace")
			}
		}
	}
}

func Record(ctx context.Context, operation, model string, start time.Time, input, output int, err error) {
	t, _ := ctx.Value(key{}).(*trace)
	if t == nil || t.id == "" || t.exporter.queue == nil {
		return
	}
	end := time.Now().UTC()
	body := map[string]any{"id": uuid.NewString(), "name": operation, "traceId": t.id,
		"startTime": start.UTC(), "endTime": end, "environment": t.exporter.env}
	kind := "span-create"
	if model != "" {
		kind = "generation-create"
		body["model"] = model
		body["usageDetails"] = map[string]int{"input": input, "output": output, "total": input + output}
	}
	if err != nil {
		body["level"] = "ERROR"
	}
	t.mu.Lock()
	t.events = append(t.events, event{uuid.NewString(), kind, end, body})
	t.mu.Unlock()
}

func (e *exporter) publish() {
	defer close(e.done)
	for batch := range e.queue {
		if !e.send(batch) {
			slog.Warn("Langfuse trace delivery failed")
		}
	}
}

// Langfuse's public ingestion endpoint accepts batches of trace-create,
// span-create and generation-create events authenticated with HTTP Basic.
func (e *exporter) send(batch []event) bool {
	payload, err := json.Marshal(map[string]any{"batch": batch})
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(e.settings.Host, "/")+"/api/public/ingestion", bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.SetBasicAuth(e.settings.PublicKey, e.settings.SecretKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode == 207 {
		var result struct{ Errors []json.RawMessage }
		return json.NewDecoder(resp.Body).Decode(&result) == nil && len(result.Errors) == 0
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
