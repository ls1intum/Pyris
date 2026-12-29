package llm

// This file decides whether and when a failed request is repeated.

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

// transientError marks a lost connection or an unusable reply. Go reports a
// lost connection with many types, and some of them are not exported.
// cause is the original error.
type transientError struct{ cause error }

// Error returns the text of the cause.
func (e transientError) Error() string { return e.cause.Error() }

// Unwrap returns the cause, for example for [errors.Is].
func (e transientError) Unwrap() error { return e.cause }

// lostConnection returns err as a [transientError].
func lostConnection(err error) error {
	return transientError{fmt.Errorf("model provider connection failed: %w", err)}
}

// retryAfter returns the pause that the provider asks for in its headers, or -1
// if there is none. It accepts milliseconds, seconds and a date.
//
// A number above 30 seconds is returned as 31 seconds, and a date as the time
// until then. If a request follows the wish of the provider,
// [providerRequest.retryDelay] gives up when the pause is longer than 30
// seconds.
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

// retryDelay returns how long to wait before the next attempt, and whether
// there should be one. attempt starts at zero.
//
// Repeated are timeouts, lost connections, rate limits and errors of the
// server. All other refusals would only be refused again. Without a wish of the
// provider, the pause doubles with every attempt up to 16 seconds. A random
// part keeps parallel requests from coming back at the same moment.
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
		// A user does not wait longer than 30 seconds for the next attempt.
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
