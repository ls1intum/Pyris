package telemetry

// This file collects the spans of a run.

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

// traceKey is the key of the current [trace] in a context.
type traceKey struct{}

// span is one timed operation in the JSON form of the OpenTelemetry protocol:
// the run itself or one call within it.
type span struct {
	TraceID string `json:"traceId"`
	ID      string `json:"spanId"`
	// Parent is the ID of the span of the run. It is empty for the run itself.
	Parent string `json:"parentSpanId,omitempty"`
	Name   string `json:"name"`
	// Kind is 1, which means an internal operation.
	Kind int `json:"kind"`
	// Start and End are nanoseconds since 1970 as text.
	Start      string      `json:"startTimeUnixNano"`
	End        string      `json:"endTimeUnixNano"`
	Attributes []attribute `json:"attributes"`
}

// attribute is a named value of a span. Pyris only uses text values.
type attribute struct {
	Key   string `json:"key"`
	Value struct {
		Text string `json:"stringValue"`
	} `json:"value"`
}

// trace collects the spans of one run. The trace that [Init] creates only
// carries the exporter and has no ID.
type trace struct {
	exporter *exporter
	// id identifies the run in Langfuse. It is random.
	id string
	// rootSpanID is the ID of the span that stands for the whole run.
	rootSpanID string
	// name is the name of the pipeline.
	name string
	// runDigest is the shortened hash of the run ID, or empty for a request
	// without a run.
	runDigest string
	// mu protects spans, because a run can call several models at the same
	// time.
	mu    sync.Mutex
	spans []span
}

// StartRun begins the telemetry of one run. Use the returned context for
// everything that belongs to it, and call the returned function once with the
// result.
//
// pipeline is the name in the log and in the trace. run is the run ID and can
// be empty. Even a run ID that looks harmless was a credential in older Artemis
// versions. Only a digest is used.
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
		// Sentry does not get the cause of a failure. The log has it under the
		// same digest.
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

// RecordCall adds a call to the trace of its run. operation is a name such as
// "chat_pipeline.chat". input and output are token counts, or zero if they are
// unknown. Without a model, the entry is an ordinary step.
//
// It does nothing outside a run or without Langfuse.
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

// addSpan adds a span that ends now. attributes are pairs of name and value.
//
// Langfuse filters by the attributes of single spans, so each one carries those
// of its run.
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

// randomID returns random bytes as hexadecimal text.
func randomID(bytes int) string {
	id := make([]byte, bytes)
	_, _ = rand.Read(id)
	return hex.EncodeToString(id)
}
