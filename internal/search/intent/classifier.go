// Package intent classifies global-search queries using the pinned SetFit model.
package intent

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"time"
)

type Intent string

const (
	SkipAI    Intent = "skip_ai"
	TriggerAI Intent = "trigger_ai"
)

type model interface {
	classify(context.Context, string) (Intent, error)
	close() error
}

// Classifier lazily opens a shared intent model. A load failure can be retried
// on the next query, for example if model files are mounted after startup.
type Classifier struct {
	modelDir       string
	runtimeLibrary string
	mu             sync.RWMutex
	model          model
	closed         bool
	warnOnce       sync.Once
}

func New(modelDir, runtimeLibrary string) *Classifier {
	if modelDir == "" {
		modelDir = filepath.Join("models", "global_search_intent", "onnx")
	}
	return &Classifier{modelDir: modelDir, runtimeLibrary: runtimeLibrary}
}

func (c *Classifier) WarmUp(ctx context.Context) {
	started := time.Now()
	c.mu.Lock()
	err := c.load(ctx)
	c.mu.Unlock()
	if err == nil {
		slog.InfoContext(ctx, "Intent classifier ready", "duration", time.Since(started))
	} else {
		c.logFailure(ctx, err)
	}
}

// Classify allows answer generation if the local intent model is unavailable.
func (c *Classifier) Classify(ctx context.Context, query string) Intent {
	value, err := c.classify(ctx, query)
	if err != nil {
		c.logFailure(ctx, err)
		return TriggerAI
	}
	return value
}

func (c *Classifier) classify(ctx context.Context, query string) (Intent, error) {
	c.mu.RLock()
	if c.model != nil {
		defer c.mu.RUnlock()
		return c.model.classify(ctx, query)
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(ctx); err != nil {
		return "", err
	}
	return c.model.classify(ctx, query)
}

func (c *Classifier) load(ctx context.Context) error {
	if c.closed {
		return errors.New("intent classifier is closed")
	}
	if c.model != nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	opened, err := openModel(c.modelDir, c.runtimeLibrary)
	if err != nil {
		return err
	}
	if _, err := opened.classify(ctx, "warmup"); err != nil {
		_ = opened.close()
		return err
	}
	c.model = opened
	return nil
}

func (c *Classifier) logFailure(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		c.warnOnce.Do(func() {
			slog.WarnContext(ctx, "Global search intent model failed; allowing answer generation", "error", err)
		})
	}
}

func (c *Classifier) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.model == nil {
		return nil
	}
	err := c.model.close()
	c.model = nil
	return err
}
