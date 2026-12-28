package vector

// This file repeats operations while the database is overloaded or not
// reachable.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ErrRateLimited means that the database was still overloaded after the last
// attempt. Artemis can try again later.
var ErrRateLimited = errors.New("Weaviate transient retry budget exhausted")

// retryContextKey is the key of the [retryBudget] in a context.
type retryContextKey struct{}

// retryBudget is the time that a request may still spend with pauses.
type retryBudget struct {
	// mu protects remaining, because the operations of a request can run in
	// parallel.
	mu        sync.Mutex
	remaining time.Duration
}

// WithRetryBudget returns a context in which all operations of this package
// share 8 seconds for pauses. A request with many operations would otherwise
// wait again for each one. A context that already has a budget is returned
// unchanged.
func WithRetryBudget(ctx context.Context) context.Context {
	if _, ok := ctx.Value(retryContextKey{}).(*retryBudget); ok {
		return ctx
	}
	return context.WithValue(ctx, retryContextKey{}, &retryBudget{remaining: 8 * time.Second})
}

// retry calls operation until it succeeds, at most six times. Only errors of an
// overload are repeated, see [isTransient]. The pauses grow and have a random
// part.
//
// It returns [ErrRateLimited] together with the last error if the attempts or
// the budget are used up.
func retry(ctx context.Context, operation func() error) error {
	ctx = WithRetryBudget(ctx)
	budget := ctx.Value(retryContextKey{}).(*retryBudget)
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := operation()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil || !isTransient(err) {
			return err
		}
		maxDelay := min(4*time.Second, 250*time.Millisecond<<attempt)
		delay := maxDelay/2 + rand.N(maxDelay/2)
		if attempt == 5 || !budget.take(delay) {
			return fmt.Errorf("%w after %d attempts: %w", ErrRateLimited, attempt+1, err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

// take reduces the budget by delay, or returns false if not enough is left.
func (b *retryBudget) take(delay time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if delay > b.remaining {
		return false
	}
	b.remaining -= delay
	return true
}

// isTransient reports whether another attempt can help.
func isTransient(err error) bool {
	// A search that got no answer has already blocked a chat for the whole time
	// limit. Another attempt would do it again. Writes use HTTP and can take
	// long while Weaviate builds its index, so they get another chance below.
	if status.Code(err) == codes.DeadlineExceeded {
		return false
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return true
	}
	if hasStatus(err, http.StatusTooManyRequests) || hasStatus(err, http.StatusServiceUnavailable) ||
		hasStatus(err, http.StatusBadGateway) || hasStatus(err, http.StatusGatewayTimeout) {
		return true
	}
	if status.Code(err) == codes.Unavailable {
		return true
	}
	// Weaviate reports many problems only as text.
	message := strings.ToLower(err.Error())
	for _, marker := range []string{
		"read-only", "read only", "resource pressure", "overloaded", "rate limit",
		"temporarily unavailable", "timed out", "timeout", "connection reset", "connection aborted",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}
