// Package struggle decides whether Iris offers help to a student who seems to
// be stuck in a programming exercise.
//
// The editor of the student notices signs of trouble, for example several
// builds without a new successful test, and Artemis sends them as a signal. The
// student has not asked for anything, so a wrong or a repeated hint disturbs.
// [Service.Intervene] asks a model to look at the code and to decide. The
// intent of a request selects one of three tasks:
//
//   - decide: Is there a useful hint, and how loudly is it shown? Saying
//     nothing is allowed.
//   - help_request: The student has asked for a hint. Saying nothing is a
//     failure.
//   - confirm_close: Is the problem solved?
//
// The model answers with JSON. Artemis marks a line in the editor from it, so
// the package trusts nothing in it: a line must exist in a file that was sent,
// and an unclear answer means silence.
//
// The tools for the submission are in artemistools. This package adds one that
// shows what the student has changed since the last build.
package struggle
