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

type traceKey struct{}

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
	exporter   *exporter
	id         string
	rootSpanID string
	name       string
	runDigest  string
	mu         sync.Mutex
	spans      []span
}

// Start associates model calls with their pipeline. Even valid UUIDs were
// authentication tokens on older Artemis releases, so no raw run ID leaves
// the process. A digest lets operators correlate retries of a single run.
func StartRun(ctx context.Context, pipeline, run string) (context.Context, func(error)) {
	logAttributes := []slog.Attr{slog.String("pipeline", pipeline)}
	if run != "" {
		digest := sha256.Sum256([]byte(run))
		run = "run-" + hex.EncodeToString(digest[:12])
		logAttributes = append(logAttributes, slog.String("run", run))
	}
	ctx = context.WithValue(ctx, logAttributesKey{}, logAttributes)
	parent, _ := ctx.Value(traceKey{}).(*trace)
	if parent == nil {
		return ctx, func(error) {}
	}
	target := parent.exporter
	current := &trace{exporter: target, id: randomID(16), rootSpanID: randomID(8), name: pipeline, runDigest: run}
	ctx = context.WithValue(ctx, traceKey{}, current)
	begin := time.Now()
	var hub *sentry.Hub
	var transaction *sentry.Span
	if target.sentry != nil {
		hub = sentry.NewHub(target.sentry, sentry.NewScope())
		// The service log has the cause under the same run digest.
		hub.Scope().SetTag("run", run)
		ctx = sentry.SetHubOnContext(ctx, hub)
		if target.sentry.Options().EnableTracing {
			transaction = sentry.StartTransaction(ctx, pipeline, sentry.WithOpName("pyris.pipeline"))
			ctx = transaction.Context()
		}
	}
	return ctx, func(err error) {
		if hub != nil && err != nil && ctx.Err() == nil {
			hub.CaptureMessage("Pyris " + pipeline + " failed")
		}
		if transaction != nil {
			if err != nil {
				transaction.Status = sentry.SpanStatusInternalError
			}
			transaction.Finish()
		}
		if target.queue != nil {
			current.addSpan(current.rootSpanID, "", pipeline, begin, err, "langfuse.observation.type", "span")
			current.mu.Lock()
			batch := current.spans
			current.spans = nil
			current.mu.Unlock()
			select {
			case target.queue <- batch:
			default:
				slog.Warn("Langfuse queue full, dropping a trace")
			}
		}
	}
}

// Record adds a model call to the trace of its pipeline.
func RecordCall(ctx context.Context, operation, model string, start time.Time, input, output int, err error) {
	current, _ := ctx.Value(traceKey{}).(*trace)
	if current == nil || current.id == "" || current.exporter.queue == nil {
		return
	}
	if model == "" {
		current.addSpan(randomID(8), current.rootSpanID, operation, start, err, "langfuse.observation.type", "span")
		return
	}
	usage, _ := json.Marshal(map[string]int{"input": input, "output": output, "total": input + output})
	current.addSpan(randomID(8), current.rootSpanID, operation, start, err, "langfuse.observation.type", "generation",
		"langfuse.observation.model.name", model, "langfuse.observation.usage_details", string(usage))
}

// add ends a span now. Langfuse filters by the attributes of single spans, so
// each one carries those of its trace.
func (t *trace) addSpan(id, parent, name string, start time.Time, err error, attributes ...string) {
	attributes = append(attributes, "langfuse.trace.name", t.name, "langfuse.environment", t.exporter.environment)
	if t.runDigest != "" {
		attributes = append(attributes, "langfuse.session.id", t.runDigest)
	}
	if err != nil {
		attributes = append(attributes, "langfuse.observation.level", "ERROR")
	}
	ended := span{TraceID: t.id, ID: id, Parent: parent, Name: name, Kind: 1,
		Start: strconv.FormatInt(start.UnixNano(), 10), End: strconv.FormatInt(time.Now().UnixNano(), 10)}
	for pair := range slices.Chunk(attributes, 2) {
		converted := attribute{Key: pair[0]}
		converted.Value.Text = pair[1]
		ended.Attributes = append(ended.Attributes, converted)
	}
	t.mu.Lock()
	t.spans = append(t.spans, ended)
	t.mu.Unlock()
}

func randomID(bytes int) string {
	id := make([]byte, bytes)
	_, _ = rand.Read(id)
	return hex.EncodeToString(id)
}
