package job

import (
	"slices"
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

type Progress struct {
	Reporter callback.Reporter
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

func (p *Progress) ReportStageProgress(name string, done, total int) {
	p.Reporter.Progress(callback.Fields{
		"stageName": name, "stageProgress": done, "stageTotal": total,
	})
}

func (p *Progress) ReportStage(name string) {
	p.Reporter.Progress(callback.Fields{"stageName": name, "stageProgress": nil, "stageTotal": nil})
}
