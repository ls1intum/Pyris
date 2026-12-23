// Package telemetry exports pipeline and model timing without serializing
// requests, source material, provider output, URLs or exception text.
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
)

type key struct{}

type exporter struct {
	settings config.Langfuse
	client   *http.Client
	sentry   *sentry.Client
	env      string
	queue    chan []span
	done     chan struct{}
}

// span is one span of the OpenTelemetry protocol in its JSON form.
type span struct {
	TraceID    string      `json:"traceId"`
	ID         string      `json:"spanId"`
	Parent     string      `json:"parentSpanId,omitempty"`
	Name       string      `json:"name"`
	Kind       int         `json:"kind"`
	Start      string      `json:"startTimeUnixNano"`
	End        string      `json:"endTimeUnixNano"`
	Attributes []attribute `json:"attributes"`
}

type attribute struct {
	Key   string `json:"key"`
	Value struct {
		Text string `json:"stringValue"`
	} `json:"value"`
}

type trace struct {
	exporter *exporter
	id       string
	root     string
	name     string
	run      string
	mu       sync.Mutex
	spans    []span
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
		e.queue = make(chan []span, 128)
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
	t := &trace{exporter: e, id: randomID(16), root: randomID(8), name: name, run: run}
	ctx = context.WithValue(ctx, key{}, t)
	begin := time.Now()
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
			t.add(t.root, "", name, begin, err, "langfuse.observation.type", "span")
			t.mu.Lock()
			batch := t.spans
			t.spans = nil
			t.mu.Unlock()
			select {
			case e.queue <- batch:
			default:
				slog.Warn("Langfuse queue full, dropping a trace")
			}
		}
	}
}

// Record adds a model call to the trace of its pipeline.
func Record(ctx context.Context, operation, model string, start time.Time, input, output int, err error) {
	t, _ := ctx.Value(key{}).(*trace)
	if t == nil || t.id == "" || t.exporter.queue == nil {
		return
	}
	if model == "" {
		t.add(randomID(8), t.root, operation, start, err, "langfuse.observation.type", "span")
		return
	}
	usage, _ := json.Marshal(map[string]int{"input": input, "output": output, "total": input + output})
	t.add(randomID(8), t.root, operation, start, err, "langfuse.observation.type", "generation",
		"langfuse.observation.model.name", model, "langfuse.observation.usage_details", string(usage))
}

// add ends a span now. Langfuse filters by the attributes of single spans, so
// each one carries those of its trace.
func (t *trace) add(id, parent, name string, start time.Time, err error, attributes ...string) {
	attributes = append(attributes, "langfuse.trace.name", t.name, "langfuse.environment", t.exporter.env)
	if t.run != "" {
		attributes = append(attributes, "langfuse.session.id", t.run)
	}
	if err != nil {
		attributes = append(attributes, "langfuse.observation.level", "ERROR")
	}
	s := span{TraceID: t.id, ID: id, Parent: parent, Name: name, Kind: 1,
		Start: strconv.FormatInt(start.UnixNano(), 10), End: strconv.FormatInt(time.Now().UnixNano(), 10)}
	for pair := range slices.Chunk(attributes, 2) {
		a := attribute{Key: pair[0]}
		a.Value.Text = pair[1]
		s.Attributes = append(s.Attributes, a)
	}
	t.mu.Lock()
	t.spans = append(t.spans, s)
	t.mu.Unlock()
}

func randomID(bytes int) string {
	id := make([]byte, bytes)
	_, _ = rand.Read(id)
	return hex.EncodeToString(id)
}

// publish warns once per outage. The next delivered trace ends the outage.
func (e *exporter) publish() {
	defer close(e.done)
	failing := false
	for batch := range e.queue {
		err := e.send(batch)
		if err != nil && !failing {
			slog.Warn("Langfuse trace delivery failed, further failures are not logged", "error", err)
		} else if err == nil && failing {
			slog.Info("Langfuse accepts traces again")
		}
		failing = err != nil
	}
}

// send uses the OpenTelemetry endpoint. Langfuse 4 rejects traces at the
// former /api/public/ingestion.
func (e *exporter) send(batch []span) error {
	payload, err := json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": []attribute{}},
		"scopeSpans": []any{map[string]any{"scope": map[string]string{"name": "pyris"}, "spans": batch}},
	}}})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(e.settings.Host, "/")+"/api/public/otel/v1/traces", bytes.NewReader(payload))
	if err != nil {
		return errors.New("langfuse.host is not a valid URL")
	}
	req.SetBasicAuth(e.settings.PublicKey, e.settings.SecretKey)
	req.Header.Set("Content-Type", "application/json")
	// Without this header, new traces can appear up to ten minutes late.
	req.Header.Set("X-Langfuse-Ingestion-Version", "4")
	resp, err := e.client.Do(req)
	if err != nil {
		// The URL can contain credentials, its cause names the host.
		if failure, ok := errors.AsType[*url.Error](err); ok {
			err = failure.Err
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var result struct {
		PartialSuccess struct {
			RejectedSpans json.Number `json:"rejectedSpans"`
		} `json:"partialSuccess"`
	}
	// An empty reply is fine, the login page of a proxy is not.
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil && err != io.EOF {
		return errors.New("the reply is not from Langfuse")
	}
	if n := result.PartialSuccess.RejectedSpans; n != "" && n != "0" {
		return fmt.Errorf("%s spans rejected", n)
	}
	return nil
}
