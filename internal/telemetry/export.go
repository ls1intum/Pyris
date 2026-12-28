package telemetry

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

type exporter struct {
	settings    config.Langfuse
	client      *http.Client
	sentry      *sentry.Client
	environment string
	queue       chan []span
	stopped     chan struct{}
}

func isEnabled(name string) bool { value, _ := strconv.ParseBool(os.Getenv(name)); return value }

// Init returns a process context and a shutdown hook. An optional collector
// being unreachable must never hold up a callback or the incoming HTTP request.
func Init(parent context.Context, settings config.Langfuse, client *http.Client) (context.Context, func()) {
	environment := os.Getenv("SENTRY_ENVIRONMENT")
	if environment == "" {
		environment = "development"
	}
	created := &exporter{client: client, environment: environment, settings: settings}
	if dsn := strings.TrimSpace(os.Getenv("SENTRY_DSN")); dsn != "" {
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

// publish warns once per outage. The next delivered trace ends the outage.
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
	if rejected := result.PartialSuccess.RejectedSpans; rejected != "" && rejected != "0" {
		return fmt.Errorf("%s spans rejected", rejected)
	}
	return nil
}
