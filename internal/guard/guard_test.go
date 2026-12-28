package guard

// This file tests that a panic reaches only the caller of the function.

import (
	"errors"
	"testing"
)

// TestPanicFailsOnlyItsCaller protects the reason for this package: a panic in
// one function becomes an error of its own call or group, and parallel work
// next to it still finishes.
func TestPanicFailsOnlyItsCaller(t *testing.T) {
	ctx := t.Context()
	if value, err := Call(ctx, func() (int, error) { return 7, nil }); value != 7 || err != nil {
		t.Errorf("result changed: %d, %v", value, err)
	}
	if _, err := Call(ctx, func() (int, error) { panic("defect") }); !errors.Is(err, errPanic) {
		t.Errorf("lost the panic: %v", err)
	}
	group, groupCtx := WithContext(ctx)
	group.Go(func() error { var m map[string]int; m["defect"] = 1; return nil })
	group.Go(func() error { <-groupCtx.Done(); return groupCtx.Err() })
	if err := group.Wait(); !errors.Is(err, errPanic) {
		t.Errorf("group did not fail: %v", err)
	}
	var workers WaitGroup
	done := false
	workers.Go(ctx, func() { panic("defect") })
	workers.Go(ctx, func() { done = true })
	workers.Wait()
	if !done {
		t.Error("a panic stopped the other work")
	}
}
