package tutortest

// This file replaces Artemis.

import "github.com/ls1intum/Pyris/internal/callback"

// Reporter records the callbacks of a pipeline. It must be used by one
// goroutine.
type Reporter struct {
	// Updates are the messages that wait for an answer.
	Updates []callback.Fields
	// Frames are the messages that report progress.
	Frames   []callback.Fields
	Commands []callback.Fields
	// Drafts contains every version of the draft that the student would see.
	Drafts []string
	// raw is the streamed text before it is cleaned.
	raw string
	// Draft is the present version.
	Draft string
	// Resets counts how often the draft was removed.
	Resets int
	// AcceptCommands is the answer of the browser to every command.
	AcceptCommands bool
	// OnUpdate decides whether Artemis has received an update. Without it,
	// every update arrives.
	OnUpdate func(callback.Fields) bool
}

// Update records a message.
func (r *Reporter) Update(fields callback.Fields) bool {
	r.Updates = append(r.Updates, fields)
	if r.OnUpdate != nil {
		return r.OnUpdate(fields)
	}
	return true
}

// Progress records a message.
func (r *Reporter) Progress(fields callback.Fields) {
	r.Frames = append(r.Frames, fields)
}

// AppendDraft cleans the whole draft at once. The real reporter waits a moment
// and sends several parts together.
func (r *Reporter) AppendDraft(text string, clean func(string) string) {
	r.raw += text
	if draft := clean(r.raw); draft != r.Draft {
		r.Draft = draft
		r.Drafts = append(r.Drafts, draft)
	}
}

// ResetDraft removes the draft and counts the call.
func (r *Reporter) ResetDraft() { r.raw, r.Draft = "", ""; r.Resets++ }

// Flush does nothing, because nothing is waiting.
func (r *Reporter) Flush() {}

// SendCommand records a command and returns AcceptCommands.
func (r *Reporter) SendCommand(command callback.Fields) (bool, error) {
	r.Commands = append(r.Commands, command)
	return r.AcceptCommands, nil
}

// Final returns the first message that is marked as the final answer, or nil.
func (r *Reporter) Final() callback.Fields {
	for _, fields := range r.Updates {
		if fields["final"] == true {
			return fields
		}
	}
	return nil
}
