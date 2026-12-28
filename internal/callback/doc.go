// Package callback sends the progress and the result of a run to Artemis.
//
// Artemis starts a run with a request that Pyris answers at once. Everything
// that happens later is sent to a callback address of that run: activities,
// parts of the answer, the answer itself, token counts and the final state.
// This package owns the order, the repetition and the exact JSON of these
// messages.
//
// It does not know what the fields mean and does not produce them. That is the
// task of the pipelines in tutor, search and ingest.
//
// # How a run uses it
//
// internal/server or internal/worker creates a [Sender] with [NewSender] and
// runs the pipeline inside [Execute]. The pipeline sees the sender only as a
// [Reporter]. It sends updates while it works and returns the fields of its
// result. Execute sends them as the last message, or the failure if there was
// one.
//
// All status messages of a run go through one goroutine,
// [Sender.deliverUntilFinished]. An old activity can therefore never arrive
// after the answer. Only a command, which moves the view of a student, is sent
// directly, because the pipeline needs the reply of Artemis at once.
//
// # What a message contains
//
// Every message contains all fields of its pipeline, see [Sender.frame]. Fields
// without a value are null or empty, because Artemis replaces its state with
// each message. A draft is the exception: it leaves out the fields without a
// value, so that it does not delete what earlier messages have set.
//
// # What users see of an error
//
// An error can contain prompts or credentials. Artemis therefore gets a general
// message, unless the pipeline has created the error with [Failure]. The log
// gets the whole chain of causes.
package callback
