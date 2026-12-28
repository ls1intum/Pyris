package vector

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

var ErrRateLimited = errors.New("Weaviate transient retry budget exhausted")

type retryContextKey struct{}

type retryBudget struct {
	mu        sync.Mutex
	remaining time.Duration
}

// WithRetry shares one backoff budget across the Weaviate operations of a request.
func WithRetryBudget(ctx context.Context) context.Context {
	if _, ok := ctx.Value(retryContextKey{}).(*retryBudget); ok {
		return ctx
	}
	return context.WithValue(ctx, retryContextKey{}, &retryBudget{remaining: 8 * time.Second})
}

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

func (b *retryBudget) take(delay time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if delay > b.remaining {
		return false
	}
	b.remaining -= delay
	return true
}

func isTransient(err error) bool {
	// A search that got no answer already blocked a chat for the whole request
	// timeout. Another attempt would do it again. Writes use HTTP and can take
	// long while Weaviate builds its index, so they get another chance.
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
