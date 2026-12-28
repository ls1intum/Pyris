package callback

// This file contains what a pipeline sees of this package.

// Fields are the JSON fields of a message. A field that is missing gets its
// empty value.
type Fields = map[string]any

// Reporter lets a pipeline report its progress. It belongs to one run. The
// interface exists because pipelines are tested without a network, with a
// reporter that records the messages.
//
// Do not change a map after it was passed to a method. It can still wait in the
// queue.
type Reporter interface {
	// Update sends a message, waits for it, and returns whether Artemis
	// accepted it.
	Update(Fields) bool
	// Progress puts a message into the queue. It returns before the message is
	// sent, but waits while the queue is full.
	Progress(Fields)
	// AppendDraft adds text of the model to the draft that the user sees. It
	// does nothing if Artemis did not ask for a draft.
	//
	// clean turns the raw text into what the user may see, for example without
	// source markers. It always gets the whole draft. A long answer has
	// thousands of parts, so clean only runs before a draft is sent. It can be
	// nil.
	AppendDraft(text string, clean func(string) string)
	// ResetDraft empties the draft, because the text so far was not the answer.
	ResetDraft()
	// Flush waits until all messages in the queue have been handled.
	Flush()
	// SendCommand asks the client of the user to do something, for example to
	// point at a line of code. It returns whether this happened. The command
	// does not go through the queue. Call [Reporter.Flush] first if the order
	// matters.
	SendCommand(Fields) (bool, error)
}
