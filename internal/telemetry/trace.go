package telemetry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
)

type key struct{}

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
