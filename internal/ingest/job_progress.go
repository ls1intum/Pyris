package ingest

import (
	"slices"
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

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
