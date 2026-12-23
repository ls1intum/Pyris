package ingest

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const emergencyMaxTokens = 16000

type runProgress struct {
	callback callback.Reporter
	mu       sync.Mutex
	usage    []llm.Usage
}

func (p *runProgress) record(usage []llm.Usage) {
	if len(usage) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.usage = append(p.usage, usage...)
}

func (p *runProgress) tokens() []llm.Usage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.usage)
}

func (p *runProgress) stage(name string, progress, total int) {
	p.callback.Progress(callback.Fields{
		"stageName": name, "stageProgress": progress, "stageTotal": total,
	})
}

func (p *runProgress) phase(name string) {
	p.callback.Progress(callback.Fields{"stageName": name, "stageProgress": nil, "stageTotal": nil})
}

func (s *Service) think(ctx context.Context, progress *runProgress, request llm.ChatRequest) (string, error) {
	resp, err := s.models.Chat(ctx, request)
	progress.record(resp.Usage)
	return strings.TrimSpace(resp.Text), err
}

func (s *Service) summarize(ctx context.Context, p *runProgress, model llm.Role, pipelineID, prompt string) (string, error) {
	text, err := s.think(ctx, p, llm.ChatRequest{
		Role: model, PipelineID: pipelineID, MaxTokens: emergencyMaxTokens, Temperature: api.Ptr(0.0),
		Messages: []llm.Message{{"role": "system", "content": prompt}},
	})
	if err == nil && text == "" {
		// A reasoning model can spend its whole output limit before it answers.
		// The slide text itself stays searchable.
		slog.WarnContext(ctx, "Model returned an empty summary", "pipeline_role", model.Pipeline)
	}
	return text, err
}

func (s *Service) embedObjects(ctx context.Context, p *runProgress, stage string, model llm.Role, objects []vector.Object, textField string) error {
	// Keep provider requests bounded while amortizing the network round trip.
	const batchSize = 32
	for start := 0; start < len(objects); start += batchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+batchSize, len(objects))
		texts := make([]string, end-start)
		for j := range texts {
			texts[j], _ = objects[start+j].Properties[textField].(string)
		}
		if p != nil {
			p.stage(stage, start, len(objects))
		}
		vectors, err := s.models.Embed(ctx, model, texts, false)
		if err != nil {
			return err
		}
		if len(vectors) != len(texts) {
			return fmt.Errorf("model returned %d vectors for %d texts", len(vectors), len(texts))
		}
		for j, embedding := range vectors {
			if len(embedding) == 0 {
				return fmt.Errorf("model returned an empty embedding")
			}
			objects[start+j].Vector = embedding
		}
	}
	return nil
}

// parallel stores outputs in input order and cancels pending calls if one
// fails. Stage progress follows completion order.
func parallel[T any](ctx context.Context, count, concurrency int, run func(context.Context, int) (T, error), done func(int)) ([]T, error) {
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
				if done != nil && ctx.Err() == nil {
					done(finished)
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

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func commandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	// yt-dlp launches FFmpeg for merging. Cancel both when Artemis revokes
	// the job so no process writes to the temporary directory after cleanup.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		// The last lines name the reason. FFmpeg can repeat a warning per frame.
		message := callback.RedactURLs(strings.TrimSpace(stderr.String()))
		return output, fmt.Errorf("%s: %w: %s", name, err, message[max(0, len(message)-1000):])
	}
	return output, nil
}
