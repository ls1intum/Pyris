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

type providerRequest struct {
	route     string
	mediaType string
	payload   []byte
	// timeout limits the wait for the next bytes, not the whole answer.
	timeout  time.Duration
	attempts int
	// timeoutRetries is lower than attempts: every timeout already blocked the
	// run for its full length.
	timeoutRetries int
	// pause replaces the usual backoff with this step for each failed attempt.
	pauseStep time.Duration
	onRetry   func()
}

func jsonRequest(model Model, route string, body any) (providerRequest, error) {
	payload, err := json.Marshal(body)
	timeout := time.Duration(model.RequestTimeoutSeconds * float64(time.Second))
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	return providerRequest{route: route, mediaType: "application/json", payload: payload, timeout: timeout, attempts: 5, timeoutRetries: 1}, err
}

func (c *Client) send(ctx context.Context, model Model, request providerRequest, consume func(*http.Response) error) error {
	var timeouts int
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := c.attempt(ctx, model, request, consume)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			timeouts++
		}
		delay, retry := request.retryDelay(err, attempt)
		if !retry || attempt+1 >= request.attempts || timeouts > request.timeoutRetries {
			slog.WarnContext(ctx, "Model request failed", "model", model.ID, "route", request.route, "attempt", attempt+1, "error", err)
			return err
		}
		slog.WarnContext(ctx, "Model request failed, retrying", "model", model.ID, "route", request.route, "attempt", attempt+1, "wait", delay, "error", err)
		if request.onRetry != nil {
			request.onRetry()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (c *Client) attempt(parent context.Context, model Model, request providerRequest, consume func(*http.Response) error) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	silence := time.AfterFunc(request.timeout, func() { cancel(context.DeadlineExceeded) })
	defer silence.Stop()
	err := c.exchangeOnce(ctx, model, request, func() { silence.Reset(request.timeout) }, consume)
	if err != nil && parent.Err() == nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func (c *Client) exchangeOnce(ctx context.Context, model Model, request providerRequest, progress func(), consume func(*http.Response) error) error {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(model, request.route), bytes.NewReader(request.payload))
	if err != nil {
		return errors.New("invalid model endpoint")
	}
	httpRequest.Header.Set("Content-Type", request.mediaType)
	if strings.HasPrefix(model.Type, "azure_") {
		httpRequest.Header.Set("api-key", model.APIKey)
	} else if model.APIKey != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+model.APIKey)
	} else if model.Type == "ollama" && model.Username != "" && model.Password != "" {
		httpRequest.SetBasicAuth(model.Username, model.Password)
	}
	stopWatch := watchdog.WatchModelCall(ctx)
	defer stopWatch()
	res, err := c.http.Do(httpRequest)
	if err != nil {
		// The URL wrapper can include request parameters. Preserve only its
		// cause, which carries connection and timeout classification.
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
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

func (c *Client) postJSON(ctx context.Context, model Model, request providerRequest, target any) error {
	start := time.Now()
	err := c.send(ctx, model, request, func(res *http.Response) error {
		return json.NewDecoder(res.Body).Decode(target)
	})
	telemetry.RecordCall(ctx, request.route, model.Model, start, 0, 0, err)
	return err
}
