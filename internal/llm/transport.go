package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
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
	retryAfter time.Duration
}

func (e *HTTPError) Error() string { return fmt.Sprintf("model provider returned HTTP %d", e.Status) }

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

func retryDelay(err error, attempt int) (time.Duration, bool) {
	var status *HTTPError
	var network net.Error
	if errors.As(err, &status) {
		switch status.Status {
		case 408, 409, 429:
		default:
			if status.Status < 500 {
				return 0, false
			}
		}
		if status.retryAfter >= 0 {
			return status.retryAfter, status.retryAfter <= 30*time.Second
		}
	} else if !errors.As(err, &network) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, false
	}
	ceiling := time.Second << min(attempt, 4)
	return ceiling/2 + rand.N(ceiling/2), true
}

type request struct {
	route, mediaType string
	payload          []byte
	timeout          time.Duration
	attempts         int
	onRetry          func()
}

func jsonRequest(m Model, route string, body any) (request, error) {
	b, err := json.Marshal(body)
	timeout := time.Duration(m.RequestTimeoutSeconds * float64(time.Second))
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	return request{route: route, mediaType: "application/json", payload: b, timeout: timeout, attempts: 5}, err
}

func (c *Client) send(ctx context.Context, m Model, r request, consume func(*http.Response) error) error {
	var timeouts int
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		attemptCtx, cancel := context.WithTimeout(ctx, r.timeout)
		err := c.attempt(attemptCtx, m, r, consume)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt+1 >= r.attempts {
			return err
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			timeouts++
			if timeouts > 1 && r.route != "audio/transcriptions" {
				return err
			}
		}
		delay, retry := retryDelay(err, attempt)
		if !retry {
			return err
		}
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

func (c *Client) attempt(ctx context.Context, m Model, r request, consume func(*http.Response) error) error {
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
			return u.Err
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if res.StatusCode == 400 && (bytes.Contains(data, []byte("content_filter")) || bytes.Contains(data, []byte("ResponsibleAIPolicyViolation"))) {
			return ErrContentFiltered
		}
		return &HTTPError{Status: res.StatusCode, retryAfter: retryAfter(res.Header)}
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
