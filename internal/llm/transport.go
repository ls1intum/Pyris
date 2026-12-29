package llm

// This file sends a request over HTTP and repeats it. All kinds of models use
// it.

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

// responseBody reports that data arrives. It keeps the timer of
// [Client.attempt] from ending a long answer that is still being written.
type responseBody struct {
	io.ReadCloser
	// progress is called after each successful read.
	progress func()
}

// Read reads from the connection and marks a broken connection as transient.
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

// providerRequest is a request that is ready to be sent, with the rules for its
// repetition.
type providerRequest struct {
	// route is the part of the address that [endpoint] adds.
	route     string
	mediaType string
	payload   []byte
	// timeout limits the wait for the next bytes, not the whole answer.
	timeout time.Duration
	// attempts is the largest number of attempts, including the first.
	attempts int
	// timeoutRetries is lower than attempts, because every timeout has already
	// blocked the run for its full length.
	timeoutRetries int
	// pauseStep replaces the usual pause. The pause is this step multiplied by
	// the number of failed attempts. A pause that the provider asks for is
	// ignored then.
	pauseStep time.Duration
	// onRetry is called before each repetition. It can be nil.
	onRetry func()
}

// jsonRequest encodes body and applies the usual rules: five attempts, but only
// one repetition after a timeout.
func jsonRequest(model Model, route string, body any) (providerRequest, error) {
	payload, err := json.Marshal(body)
	timeout := time.Duration(model.RequestTimeoutSeconds * float64(time.Second))
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	return providerRequest{route: route, mediaType: "application/json", payload: payload, timeout: timeout, attempts: 5, timeoutRetries: 1}, err
}

// send sends a request until an attempt succeeds, and passes the response to
// consume. An error of consume counts as a failed attempt, so consume has to
// start again each time.
//
// It returns the last error, or the error of ctx if the run was canceled.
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

// attempt makes one attempt and cancels it when nothing has arrived for the
// timeout of the request. The error is then [context.DeadlineExceeded].
func (c *Client) attempt(parent context.Context, model Model, request providerRequest, consume func(*http.Response) error) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	silence := time.AfterFunc(request.timeout, func() { cancel(context.DeadlineExceeded) })
	defer silence.Stop()
	err := c.exchangeOnce(ctx, model, request, func() { silence.Reset(request.timeout) }, consume)
	// The transport reports only that it was canceled. The cause says that it
	// was the timer.
	if err != nil && parent.Err() == nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// exchangeOnce sends the request and calls consume for a successful response.
// progress is called while data arrives.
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
	// The watchdog reacts if this call does not return after its context has
	// ended.
	stopWatch := watchdog.WatchModelCall(ctx)
	defer stopWatch()
	res, err := c.http.Do(httpRequest)
	if err != nil {
		// The wrapper contains the URL, which can have a key as a parameter.
		// Only its cause is used.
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

// postJSON sends a request, decodes the JSON reply into target and records the
// call without token counts.
func (c *Client) postJSON(ctx context.Context, model Model, request providerRequest, target any) error {
	start := time.Now()
	err := c.send(ctx, model, request, func(res *http.Response) error {
		return json.NewDecoder(res.Body).Decode(target)
	})
	telemetry.RecordCall(ctx, request.route, model.Model, start, 0, 0, err)
	return err
}
