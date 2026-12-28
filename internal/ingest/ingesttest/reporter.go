package ingesttest

import (
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
)

type Reporter struct {
	mu      sync.Mutex
	Frames  []callback.Fields
	Updates []callback.Fields
}

func (r *Reporter) Progress(fields callback.Fields) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Frames = append(r.Frames, fields)
}

func (r *Reporter) Update(fields callback.Fields) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Updates = append(r.Updates, fields)
	return true
}

func (r *Reporter) AppendDraft(string, func(string) string) {}

func (r *Reporter) ResetDraft() {}

func (r *Reporter) Flush() {}

func (r *Reporter) SendCommand(callback.Fields) (bool, error) { return false, nil }
