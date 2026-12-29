package telemetry

// This file connects to Langfuse and Sentry and sends the finished traces.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
)

// exporter holds the connections. One exporter serves the whole process.
type exporter struct {
	settings config.Langfuse
	client   *http.Client
	// sentry is nil if SENTRY_DSN is not set.
	sentry *sentry.Client
	// environment is the name of the installation, for example "staging".
	environment string
	// queue contains the spans of finished runs. It is nil if Langfuse is not
	// enabled.
	queue chan []span
	// stopped is closed when all traces in the queue have been handled.
	stopped chan struct{}
}

// isEnabled returns the value of a boolean environment variable. A missing or
// invalid value counts as false.
func isEnabled(name string) bool { value, _ := strconv.ParseBool(os.Getenv(name)); return value }

// Init connects to the services and returns the context that the process must
// use. The returned function sends what is left and must be called at the end.
// It takes about 5 seconds at most.
//
// Sentry is configured with environment variables, Langfuse with settings. A
// wrong Sentry configuration is logged and ignored, because telemetry must not
// prevent the start.
func Init(parent context.Context, settings config.Langfuse, client *http.Client) (context.Context, func()) {
	environment := os.Getenv("SENTRY_ENVIRONMENT")
	if environment == "" {
		environment = "development"
	}
	created := &exporter{client: client, environment: environment, settings: settings}
	if dsn := strings.TrimSpace(os.Getenv("SENTRY_DSN")); dsn != "" {
		// Every run is recorded, but only 1 percent on a staging system.
		rate := 1.0
		if environment == "staging" {
			rate = .01
		}
		server := os.Getenv("SENTRY_SERVER_NAME")
		if server == "" {
			server = "localhost"
		}
		var err error
		created.sentry, err = sentry.NewClient(sentry.ClientOptions{
			Dsn: dsn, Environment: environment, ServerName: server, Release: os.Getenv("SENTRY_RELEASE"),
			EnableTracing: isEnabled("SENTRY_ENABLE_TRACING"), TracesSampleRate: rate,
			AttachStacktrace: isEnabled("SENTRY_ATTACH_STACKTRACE"), SendDefaultPII: false,
		})
		if err != nil {
			slog.Warn("Sentry configuration is invalid")
		}
	}
	if settings.Enabled {
		created.queue = make(chan []span, 128)
		created.stopped = make(chan struct{})
		go guard.Do(parent, created.sendQueuedTraces)
	}
	if created.sentry == nil && created.queue == nil {
		return parent, func() {}
	}
	return context.WithValue(parent, traceKey{}, &trace{exporter: created}), func() {
		if created.sentry != nil {
			created.sentry.Flush(2 * time.Second)
			created.sentry.Close()
		}
		if created.queue != nil {
			close(created.queue)
			select {
			case <-created.stopped:
			case <-time.After(3 * time.Second):
			}
		}
	}
}

// sendQueuedTraces sends one trace after the other until the queue is closed.
// It logs only the first failure of an outage and the end of the outage.
func (e *exporter) sendQueuedTraces() {
	defer close(e.stopped)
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

// send sends the spans of one run. It uses the OpenTelemetry route, because
// Langfuse 4 no longer accepts traces at its own older route.
//
// The error contains neither the URL nor the keys.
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
	// An empty reply is fine. The login page of a proxy is not, although it
	// comes with the status 200.
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil && err != io.EOF {
		return errors.New("the reply is not from Langfuse")
	}
	if rejected := result.PartialSuccess.RejectedSpans; rejected != "" && rejected != "0" {
		return fmt.Errorf("%s spans rejected", rejected)
	}
	return nil
}
