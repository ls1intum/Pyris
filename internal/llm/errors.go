package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ErrContentFiltered lets slide interpretation degrade to the extracted text.
var ErrContentFiltered = errors.New("model content filter")

var ErrIncomplete = errors.New("incomplete model response")

// Do not retain response text or request URLs in errors. Gateways sometimes
// echo a prompt or credential when they reject a request.
type HTTPError struct {
	Status     int
	reason     string
	retryAfter time.Duration
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("model provider returned HTTP %d%s", e.Status, e.reason)
}

var errorName = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,80}$`)

// errorReason keeps only the names a provider gives to an error and to the
// request field it rejects. They identify a wrong request without its content.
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

// A provider can accept a request and report the failure in the response.
func failedResponse(body json.RawMessage) error {
	return errors.New("model provider reported a failure" + errorReason(body))
}
