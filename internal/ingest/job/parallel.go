package job

import (
	"context"
	"sync"

	"github.com/ls1intum/Pyris/internal/guard"
)

// parallel stores outputs in input order and cancels pending calls if one
// fails. Stage progress follows completion order.
func Parallel[T any](ctx context.Context, count, concurrency int, run func(context.Context, int) (T, error), onFinished func(int)) ([]T, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]T, count)
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	finished := 0
	for range min(count, max(1, concurrency)) {
		wg.Go(func() {
			for i := range jobs {
				value, err := guard.Call(ctx, func() (T, error) { return run(ctx, i) })
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
					cancel()
					mu.Unlock()
					return
				}
				results[i] = value
				finished++
				if onFinished != nil && ctx.Err() == nil {
					onFinished(finished)
				}
				mu.Unlock()
			}
		})
	}
send:
	for i := range count {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, ctx.Err()
}
