package ingesttest

// This file replaces Artemis.

import (
	"sync"

	"github.com/ls1intum/Pyris/internal/callback"
)

// Reporter records the callbacks of a job.
type Reporter struct {
	// mu protects the other fields. Read them only after the job has ended.
	mu sync.Mutex
	// Frames are the messages that report progress.
	Frames []callback.Fields
	// Updates are the messages that wait for an answer.
	Updates []callback.Fields
}

// Progress records a message.
func (r *Reporter) Progress(fields callback.Fields) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Frames = append(r.Frames, fields)
}

// Update records a message and reports that Artemis has received it.
func (r *Reporter) Update(fields callback.Fields) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Updates = append(r.Updates, fields)
	return true
}

// AppendDraft does nothing. An ingestion has no answer that is written step by
// step.
func (r *Reporter) AppendDraft(string, func(string) string) {}

// ResetDraft does nothing.
func (r *Reporter) ResetDraft() {}

// Flush does nothing.
func (r *Reporter) Flush() {}

// SendCommand reports that nothing was sent.
func (r *Reporter) SendCommand(callback.Fields) (bool, error) { return false, nil }
