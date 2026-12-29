package llm

// This file contains the errors that callers can distinguish, and the safe
// description of a provider error.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ErrContentFiltered means that the provider refused the content. Another
// attempt gives the same result. The slide interpretation continues with the
// plain text of the slide.
var ErrContentFiltered = errors.New("model content filter")

// ErrIncomplete means that the answer ended too early to be used, mostly
// because it reached the output limit.
var ErrIncomplete = errors.New("incomplete model response")

// HTTPError is a refusal of the provider. It contains neither the text of the
// reply nor the URL, because both can contain a prompt or a key.
type HTTPError struct {
	Status int
	// reason is the result of [errorReason].
	reason string
	// retryAfter is the pause that the provider asked for, or negative if it
	// asked for none.
	retryAfter time.Duration
}

// Error returns the status and the names from the reply.
func (e *HTTPError) Error() string {
	return fmt.Sprintf("model provider returned HTTP %d%s", e.Status, e.reason)
}

// errorName matches texts that look like a name in a program. Everything else
// could be a sentence with private content.
var errorName = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,80}$`)

// errorReason returns the names that the provider gave to the error and to the
// rejected field, for example " (invalid_request_error, input[2])". They are
// enough to find a wrong request. It returns an empty string if there are none.
func errorReason(body []byte) string {
	var envelope struct{ Error json.RawMessage }
	if json.Unmarshal(body, &envelope) == nil && len(envelope.Error) > 0 {
		body = envelope.Error
	}
	var fields struct{ Code, Type, Param any }
	_ = json.Unmarshal(body, &fields)
	var names []string
	for _, field := range []any{fields.Code, fields.Type, fields.Param} {
		if name := fmt.Sprint(field); field != nil && errorName.MatchString(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// failedResponse returns the error for a failure that the provider reported
// inside a successful HTTP response.
func failedResponse(body json.RawMessage) error {
	return errors.New("model provider reported a failure" + errorReason(body))
}
