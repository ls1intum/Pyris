package intent

// This file loads the model when it is needed and handles its failures.

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"time"
)

// Intent is what the user wants from a search.
type Intent string

// The two results. The values are those of the Python service, whose
// predictions the tests compare.
const (
	// SkipAI means that the user wants to find something.
	SkipAI Intent = "skip_ai"
	// TriggerAI means that the user wants an answer.
	TriggerAI Intent = "trigger_ai"
)

// model is a loaded classifier. The interface separates the native code from
// the rest, so that both builds have the same [Classifier].
type model interface {
	// classify returns the intent of a query.
	classify(context.Context, string) (Intent, error)
	// close releases the native memory. The model must not be used after it.
	close() error
}

// Classifier classifies queries with a model that is loaded once. It can be
// used by many goroutines. If loading fails, the next query tries again, for
// example because the files were added later.
type Classifier struct {
	// modelDir contains the model, the tokenizer and the regression.
	modelDir string
	// runtimeLibrary is the path of the ONNX Runtime library, or empty for the
	// default of the system.
	runtimeLibrary string
	// mu protects model and closed. Queries hold it for reading, so
	// [Classifier.Close] waits for them.
	mu sync.RWMutex
	// model is nil until it has been loaded.
	model  model
	closed bool
	// warnOnce limits the log to one warning.
	warnOnce sync.Once
}

// New returns a classifier without loading the model. An empty modelDir means
// the directory in this repository.
func New(modelDir, runtimeLibrary string) *Classifier {
	if modelDir == "" {
		modelDir = filepath.Join("models", "global_search_intent", "onnx")
	}
	return &Classifier{modelDir: modelDir, runtimeLibrary: runtimeLibrary}
}

// WarmUp loads the model, so that the first search does not have to wait. A
// failure is only logged.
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

// Classify returns the intent of a query. If the model does not work, it
// returns [TriggerAI], because a needless answer is better than none.
func (c *Classifier) Classify(ctx context.Context, query string) Intent {
	value, err := c.classify(ctx, query)
	if err != nil {
		c.logFailure(ctx, err)
		return TriggerAI
	}
	return value
}

// classify loads the model if necessary and asks it.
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

// load loads the model and runs it once. It does nothing if the model is there.
// The caller must hold mu for writing.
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

// logFailure logs the first failure. The end of a request is no failure.
func (c *Classifier) logFailure(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		c.warnOnce.Do(func() {
			slog.WarnContext(ctx, "Global search intent model failed; allowing answer generation", "error", err)
		})
	}
}

// Close releases the model. Later queries get [TriggerAI].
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
