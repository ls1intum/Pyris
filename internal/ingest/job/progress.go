package job

import (
	"slices"
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

type Progress struct {
	Callback callback.Reporter
	mu       sync.Mutex
	usage    []llm.Usage
}

func (p *Progress) record(usage []llm.Usage) {
	if len(usage) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.usage = append(p.usage, usage...)
}

func (p *Progress) Usage() []llm.Usage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.usage)
}

func (p *Progress) Stage(name string, progress, total int) {
	p.Callback.Progress(callback.Fields{
		"stageName": name, "stageProgress": progress, "stageTotal": total,
	})
}

func (p *Progress) Phase(name string) {
	p.Callback.Progress(callback.Fields{"stageName": name, "stageProgress": nil, "stageTotal": nil})
}
