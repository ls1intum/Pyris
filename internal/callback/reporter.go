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
	Delta(text string, clean func(string) string)
	ResetDelta()
	Flush()
	Command(Fields) (bool, error)
}

// A failure carries the safe, stable code and message to return to Artemis.
// Provider errors can contain prompts or secrets and are never forwarded.
type failure struct {
	code, message string
	cause         error
}

func Failure(code, publicMessage string, cause error) error {
	return &failure{code: code, message: publicMessage, cause: cause}
}
func (f *failure) Error() string { return f.message }
func (f *failure) Unwrap() error { return f.cause }
