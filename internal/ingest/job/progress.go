package job

// This file reports the progress of a job.

import (
	"slices"
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

// Progress belongs to one job. Several goroutines can use it.
type Progress struct {
	// Reporter sends the callbacks. Set it before the first use.
	Reporter callback.Reporter
	// mu protects usage.
	mu    sync.Mutex
	usage []llm.Usage
}

// record adds the usage of one call.
func (p *Progress) record(usage []llm.Usage) {
	if len(usage) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.usage = append(p.usage, usage...)
}

// Usage returns the usage of all calls so far. It is sent with the last
// callback, also after an error.
func (p *Progress) Usage() []llm.Usage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.usage)
}

// ReportStageProgress reports that done of total parts of a stage are finished.
func (p *Progress) ReportStageProgress(name string, done, total int) {
	p.Reporter.Progress(callback.Fields{
		"stageName": name, "stageProgress": done, "stageTotal": total,
	})
}

// ReportStage reports a stage without numbers. It clears the numbers of the
// stage before, because [callback.Sender] repeats them in every message.
func (p *Progress) ReportStage(name string) {
	p.Reporter.Progress(callback.Fields{"stageName": name, "stageProgress": nil, "stageTotal": nil})
}
