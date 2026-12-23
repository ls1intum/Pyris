// Package guard keeps a panic inside the run that caused it. Go ends the whole
// process when a goroutine panics without its own recover, so one unexpected
// document in a helper goroutine would also end every open chat.
package guard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"

	"golang.org/x/sync/errgroup"
)

var errPanic = errors.New("internal error")

// Call runs fn and returns a panic as an error.
func Call[T any](ctx context.Context, fn func() (T, error)) (value T, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			slog.ErrorContext(ctx, "Recovered from a panic", "panic", fmt.Sprint(cause), "stack", string(debug.Stack()))
			err = errPanic
		}
	}()
	return fn()
}

// Do runs work that has no result to fail.
func Do(ctx context.Context, fn func()) {
	_, _ = Call(ctx, func() (struct{}, error) { fn(); return struct{}{}, nil })
}

// Group is an errgroup.Group whose functions fail the group when they panic.
type Group struct {
	ctx   context.Context
	group *errgroup.Group
}

func WithContext(parent context.Context) (*Group, context.Context) {
	group, ctx := errgroup.WithContext(parent)
	return &Group{ctx, group}, ctx
}

func (g *Group) Go(fn func() error) {
	g.group.Go(func() error {
		_, err := Call(g.ctx, func() (struct{}, error) { return struct{}{}, fn() })
		return err
	})
}

func (g *Group) SetLimit(n int) { g.group.SetLimit(n) }
func (g *Group) Wait() error    { return g.group.Wait() }

// WaitGroup is a sync.WaitGroup for functions without an error result.
type WaitGroup struct{ group sync.WaitGroup }

func (g *WaitGroup) Go(ctx context.Context, fn func()) { g.group.Go(func() { Do(ctx, fn) }) }
func (g *WaitGroup) Wait()                             { g.group.Wait() }
