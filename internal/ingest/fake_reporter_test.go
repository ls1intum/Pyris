package ingest

import (
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
)

type recordedProgress struct {
	mu          sync.Mutex
	progress    []callback.Fields
	checkpoints []callback.Fields
}

func (r *recordedProgress) Progress(fields callback.Fields) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.progress = append(r.progress, fields)
}

func (r *recordedProgress) Update(fields callback.Fields) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkpoints = append(r.checkpoints, fields)
	return true
}

func (r *recordedProgress) Delta(string, func(string) string) {}

func (r *recordedProgress) ResetDelta() {}

func (r *recordedProgress) Flush() {}

func (r *recordedProgress) Command(callback.Fields) (bool, error) { return false, nil }
