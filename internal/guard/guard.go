package guard

// This file contains the whole package: the recover in [Call] and the two kinds
// of groups that run their functions through it.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"

	"golang.org/x/sync/errgroup"
)

// errPanic is what the caller of a panicking function gets. It says nothing
// about the cause, because the text can reach a user. The log has the details.
var errPanic = errors.New("internal error")

// Call runs fn and returns a panic as an error. The panic and its stack are
// written to the log with the attributes of ctx, for example the run. The value
// is the zero value of T in that case.
func Call[T any](ctx context.Context, fn func() (T, error)) (value T, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			slog.ErrorContext(ctx, "Recovered from a panic", "panic", fmt.Sprint(cause), "stack", string(debug.Stack()))
			err = errPanic
		}
	}()
	return fn()
}

// Do runs work that has no result to fail. A panic is only visible in the log.
func Do(ctx context.Context, fn func()) {
	_, _ = Call(ctx, func() (struct{}, error) { fn(); return struct{}{}, nil })
}

// Group runs functions in parallel and stops at the first error, like
// [errgroup.Group]. A function that panics fails the group instead of the
// process. Create one with [WithContext].
type Group struct {
	// ctx is the context of the group. A recovered panic is logged with its
	// attributes.
	ctx context.Context
	// group does the actual work.
	group *errgroup.Group
}

// WithContext returns a group and a context for its functions. The context is
// canceled when the first function fails or when [Group.Wait] returns, so it
// must not be used for work after the group.
func WithContext(parent context.Context) (*Group, context.Context) {
	group, ctx := errgroup.WithContext(parent)
	return &Group{ctx, group}, ctx
}

// Go starts fn in a goroutine of the group. It blocks while the limit set by
// [Group.SetLimit] is reached.
func (g *Group) Go(fn func() error) {
	g.group.Go(func() error {
		_, err := Call(g.ctx, func() (struct{}, error) { return struct{}{}, fn() })
		return err
	})
}

// SetLimit bounds how many functions run at the same time. Call it before the
// first [Group.Go].
func (g *Group) SetLimit(n int) { g.group.SetLimit(n) }

// Wait blocks until all functions have returned and returns the first error.
func (g *Group) Wait() error { return g.group.Wait() }

// WaitGroup runs functions in parallel that have no error result. A function
// that panics ends only itself, the others continue. The zero value is ready to
// use.
// group counts the functions that still run.
type WaitGroup struct{ group sync.WaitGroup }

// Go starts fn in a goroutine. ctx only supplies the attributes for the log, it
// does not stop fn.
func (g *WaitGroup) Go(ctx context.Context, fn func()) { g.group.Go(func() { Do(ctx, fn) }) }

// Wait blocks until all functions have returned or panicked.
func (g *WaitGroup) Wait() { g.group.Wait() }
