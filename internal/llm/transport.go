package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/telemetry"
)

// ErrContentFiltered lets slide interpretation degrade to the extracted text.
var ErrContentFiltered = errors.New("model content filter")
var ErrIncomplete = errors.New("incomplete model response")

// Do not retain response text or request URLs in errors. Gateways sometimes
// echo a prompt or credential when they reject a request.
type HTTPError struct {
	Status     int
	reason     string
	retryAfter time.Duration
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("model provider returned HTTP %d%s", e.Status, e.reason)
}

var errorName = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,80}$`)

// errorReason keeps only the names a provider gives to an error and to the
// request field it rejects. They identify a wrong request without its content.
func errorReason(body []byte) string {
	var envelope struct{ Error json.RawMessage }
	if json.Unmarshal(body, &envelope) == nil && len(envelope.Error) > 0 {
		body = envelope.Error
	}
	var fields struct{ Code, Type, Param any }
	_ = json.Unmarshal(body, &fields)
	var names []string
	for _, field := range []any{fields.Code, fields.Type, fields.Param} {
		if name := fmt.Sprint(field); field != nil && errorName.MatchString(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// A provider can accept a request and report the failure in the response.
func failedResponse(body json.RawMessage) error {
	return errors.New("model provider reported a failure" + errorReason(body))
}

// transientError is a lost connection or an unusable reply. The transport
// reports the same loss under many types, some of which it does not export.
type transientError struct{ cause error }

func (e transientError) Error() string { return e.cause.Error() }
func (e transientError) Unwrap() error { return e.cause }

func lostConnection(err error) error {
	return transientError{fmt.Errorf("model provider connection failed: %w", err)}
}

// responseBody reports progress so that a long answer does not time out while
// the provider still sends it.
type responseBody struct {
	io.ReadCloser
	progress func()
}

func (b responseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.progress()
	}
	if err != nil && err != io.EOF {
		err = lostConnection(err)
	}
	return n, err
}

func endpoint(m Model, route string) string {
	switch {
	case m.Type == "ollama":
		return strings.TrimRight(m.Host, "/") + "/api/" + route
	case m.Type == "cohere_azure":
		return strings.TrimRight(m.Endpoint, "/") + "/v2/rerank"
	case m.Type == "vllm_rerank":
		return strings.TrimRight(m.BaseURL, "/") + "/" + strings.TrimLeft(m.RerankPath, "/")
	case strings.HasPrefix(m.Type, "azure_"):
		base := strings.TrimRight(m.Endpoint, "/") + "/openai/"
		if m.UseResponsesAPI {
			return base + "v1/" + route
		}
		return base + "deployments/" + url.PathEscape(m.AzureDeployment) + "/" + route + "?api-version=" + url.QueryEscape(m.APIVersion)
	default:
		base := m.BaseURL
		if base == "" {
			base = os.Getenv("OPENAI_BASE_URL")
		}
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return strings.TrimRight(base, "/") + "/" + route
	}
}

func retryAfter(h http.Header) time.Duration {
	for _, field := range []string{"Retry-After-Ms", "Retry-After"} {
		raw := h.Get(field)
		if raw == "" {
			continue
		}
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) {
			if field == "Retry-After-Ms" {
				v /= 1000
			}
			if v > 30 {
				return 31 * time.Second
			}
			return time.Duration(max(0, v) * float64(time.Second))
		}
		if field == "Retry-After" {
			if t, err := http.ParseTime(raw); err == nil {
				return max(0, time.Until(t))
			}
		}
	}
	return -1
}

func (r request) retryDelay(err error, attempt int) (time.Duration, bool) {
	var status *HTTPError
	var transient transientError
	if errors.As(err, &status) {
		switch status.Status {
		case 408, 409, 429:
		default:
			if status.Status < 500 {
				return 0, false
			}
		}
		if status.retryAfter >= 0 && r.pause == 0 {
			return status.retryAfter, status.retryAfter <= 30*time.Second
		}
	} else if !errors.As(err, &transient) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, false
	}
	if r.pause > 0 {
		return r.pause * time.Duration(attempt+1), true
	}
	ceiling := time.Second << min(attempt, 4)
	return ceiling/2 + rand.N(ceiling/2), true
}

type request struct {
	route, mediaType string
	payload          []byte
	// timeout limits the wait for the next bytes, not the whole answer.
	timeout  time.Duration
	attempts int
	// timeoutRetries is lower than attempts: every timeout already blocked the
	// run for its full length.
	timeoutRetries int
	// pause replaces the usual backoff with this step for each failed attempt.
	pause   time.Duration
	onRetry func()
}

func jsonRequest(m Model, route string, body any) (request, error) {
	b, err := json.Marshal(body)
	timeout := time.Duration(m.RequestTimeoutSeconds * float64(time.Second))
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	return request{route: route, mediaType: "application/json", payload: b, timeout: timeout, attempts: 5, timeoutRetries: 1}, err
}

func (c *Client) send(ctx context.Context, m Model, r request, consume func(*http.Response) error) error {
	var timeouts int
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := c.attempt(ctx, m, r, consume)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			timeouts++
		}
		delay, retry := r.retryDelay(err, attempt)
		if !retry || attempt+1 >= r.attempts || timeouts > r.timeoutRetries {
			slog.WarnContext(ctx, "Model request failed", "model", m.ID, "route", r.route, "attempt", attempt+1, "error", err)
			return err
		}
		slog.WarnContext(ctx, "Model request failed, retrying", "model", m.ID, "route", r.route, "attempt", attempt+1, "wait", delay, "error", err)
		if r.onRetry != nil {
			r.onRetry()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (c *Client) attempt(parent context.Context, m Model, r request, consume func(*http.Response) error) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	silence := time.AfterFunc(r.timeout, func() { cancel(context.DeadlineExceeded) })
	defer silence.Stop()
	err := c.exchange(ctx, m, r, func() { silence.Reset(r.timeout) }, consume)
	if err != nil && parent.Err() == nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func (c *Client) exchange(ctx context.Context, m Model, r request, progress func(), consume func(*http.Response) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(m, r.route), bytes.NewReader(r.payload))
	if err != nil {
		return errors.New("invalid model endpoint")
	}
	req.Header.Set("Content-Type", r.mediaType)
	if strings.HasPrefix(m.Type, "azure_") {
		req.Header.Set("api-key", m.APIKey)
	} else if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	} else if m.Type == "ollama" && m.Username != "" && m.Password != "" {
		req.SetBasicAuth(m.Username, m.Password)
	}
	stopWatch := telemetry.WatchModel(ctx)
	defer stopWatch()
	res, err := c.http.Do(req)
	if err != nil {
		// The URL wrapper can include request parameters. Preserve only its
		// cause, which carries connection and timeout classification.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return lostConnection(err)
	}
	res.Body = responseBody{res.Body, progress}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if res.StatusCode == 400 && (bytes.Contains(data, []byte("content_filter")) || bytes.Contains(data, []byte("ResponsibleAIPolicyViolation"))) {
			return ErrContentFiltered
		}
		return &HTTPError{Status: res.StatusCode, reason: errorReason(data), retryAfter: retryAfter(res.Header)}
	}
	return consume(res)
}

func (c *Client) post(ctx context.Context, m Model, r request, out any) error {
	start := time.Now()
	err := c.send(ctx, m, r, func(res *http.Response) error {
		return json.NewDecoder(res.Body).Decode(out)
	})
	telemetry.Record(ctx, r.route, m.Model, start, 0, 0, err)
	return err
}
