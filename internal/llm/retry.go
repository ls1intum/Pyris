package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

// transientError is a lost connection or an unusable reply. The transport
// reports the same loss under many types, some of which it does not export.
type transientError struct{ cause error }

func (e transientError) Error() string { return e.cause.Error() }

func (e transientError) Unwrap() error { return e.cause }

func lostConnection(err error) error {
	return transientError{fmt.Errorf("model provider connection failed: %w", err)}
}

func retryAfter(header http.Header) time.Duration {
	for _, field := range []string{"Retry-After-Ms", "Retry-After"} {
		raw := header.Get(field)
		if raw == "" {
			continue
		}
		if seconds, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(seconds) {
			if field == "Retry-After-Ms" {
				seconds /= 1000
			}
			if seconds > 30 {
				return 31 * time.Second
			}
			return time.Duration(max(0, seconds) * float64(time.Second))
		}
		if field == "Retry-After" {
			if date, err := http.ParseTime(raw); err == nil {
				return max(0, time.Until(date))
			}
		}
	}
	return -1
}

func (r providerRequest) retryDelay(err error, attempt int) (time.Duration, bool) {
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
		if status.retryAfter >= 0 && r.pauseStep == 0 {
			return status.retryAfter, status.retryAfter <= 30*time.Second
		}
	} else if !errors.As(err, &transient) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, false
	}
	if r.pauseStep > 0 {
		return r.pauseStep * time.Duration(attempt+1), true
	}
	ceiling := time.Second << min(attempt, 4)
	return ceiling/2 + rand.N(ceiling/2), true
}
