package callback

// This file separates what Artemis may see of an error from what belongs in the
// log.

import (
	"errors"
	"regexp"
	"strings"
)

// failure is an error with a text for the user.
type failure struct {
	// code is a stable name that Artemis can translate or check. It can be
	// empty.
	code string
	// message is shown to users or instructors.
	message string
	// cause is only logged. It can be nil.
	cause error
}

// Failure returns an error whose code and message are sent to Artemis when a
// pipeline returns it. The cause is only written to the log.
func Failure(code, publicMessage string, cause error) error {
	return &failure{code: code, message: publicMessage, cause: cause}
}

// Error returns the public message without the cause.
func (f *failure) Error() string { return f.message }

// Unwrap returns the cause.
func (f *failure) Unwrap() error { return f.cause }

// urlQuery matches a link that has a query.
var urlQuery = regexp.MustCompile(`(https?://[^\s"'?]+)\?[^\s"']+`)

// RedactURLs removes the query of every link. Links to videos can have an
// access token there.
func RedactURLs(text string) string { return urlQuery.ReplaceAllString(text, "$1?...") }

// logText returns the text of an error for the log, including the causes that a
// [failure] hides.
func logText(err error) string {
	text := err.Error()
	var known *failure
	for errors.As(err, &known) && known.cause != nil {
		err = known.cause
		text = strings.TrimSuffix(text, ".") + ": " + err.Error()
	}
	return RedactURLs(text)
}
