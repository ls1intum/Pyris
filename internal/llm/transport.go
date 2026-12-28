package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/telemetry"
	"github.com/ls1intum/Pyris/internal/watchdog"
)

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
	stopWatch := watchdog.WatchModelCall(ctx)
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
