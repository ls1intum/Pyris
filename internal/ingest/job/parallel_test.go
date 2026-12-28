package job

import (
	"context"
	"fmt"
	"testing"
)

func TestParallelCancelsOutstandingWork(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	_, err := Parallel(t.Context(), 5, 2, func(ctx context.Context, i int) (bool, error) {
		switch i {
		case 0:
			close(started)
			<-ctx.Done()
			close(canceled)
			return false, ctx.Err()
		case 1:
			<-started
			return false, fmt.Errorf("provider rejected a request")
		default:
			t.Errorf("started job %d after the failure", i)
			return false, nil
		}
	}, nil)
	if err == nil || err.Error() != "provider rejected a request" {
		t.Errorf("parallel unexpected error: %v", err)
	}
	select {
	case <-canceled:
	default:
		t.Fatal("the outstanding provider request was not canceled")
	}
}
