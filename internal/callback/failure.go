package callback

import (
	"errors"
	"regexp"
	"strings"
)

// A failure carries the safe, stable code and message to return to Artemis.
// Provider errors can contain prompts or secrets and are never forwarded.
type failure struct {
	code    string
	message string
	cause   error
}

func Failure(code, publicMessage string, cause error) error {
	return &failure{code: code, message: publicMessage, cause: cause}
}

func (f *failure) Error() string { return f.message }

func (f *failure) Unwrap() error { return f.cause }

var urlQuery = regexp.MustCompile(`(https?://[^\s"'?]+)\?[^\s"']+`)

// RedactURLs removes the query of every link. Video links can carry an access
// token there.
func RedactURLs(text string) string { return urlQuery.ReplaceAllString(text, "$1?...") }

// describe adds the causes that a failure hides from Artemis.
func logText(err error) string {
	text := err.Error()
	var known *failure
	for errors.As(err, &known) && known.cause != nil {
		err = known.cause
		text = strings.TrimSuffix(text, ".") + ": " + err.Error()
	}
	return RedactURLs(text)
}
