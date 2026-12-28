// Package callback delivers per-run updates to Artemis.
package callback

type Fields = map[string]any

// Reporter is owned by a single run. Fields must not change after submission.
// Update waits for delivery, Progress only enqueues, and Flush drains all
// submitted work before the caller sends a message or the final decision.
type Reporter interface {
	Update(Fields) bool
	Progress(Fields)
	// Delta appends raw model text to the visible draft. A long answer has
	// thousands of deltas, so clean runs on the whole draft only before it is
	// sent. It may be nil.
	AppendDraft(text string, clean func(string) string)
	ResetDraft()
	Flush()
	SendCommand(Fields) (bool, error)
}
