package tutor

import (
	"fmt"
	"regexp"
	"time"
)

func pythonValue[T any](value *T) string {
	if value == nil {
		return "None"
	}
	return fmt.Sprint(*value)
}

func pythonDateTime(date *time.Time) string {
	if date == nil {
		return ""
	}
	layout := "2006-01-02 15:04:05-07:00"
	if date.Nanosecond() != 0 {
		layout = "2006-01-02 15:04:05.000000-07:00"
	}
	return date.Format(layout)
}

func pythonBool(value bool) string {
	if value {
		return "True"
	}
	return "False"
}

// Match str.splitlines(keepends=True), including CRLF and files without a final newline.
const lineTerminators = "\n\r\x0b\x0c\x1c\x1d\x1e\u0085\u2028\u2029"

var linePattern = regexp.MustCompile("[^" + lineTerminators + "]*(?:\r\n|[" + lineTerminators + "]|$)")

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return linePattern.FindAllString(text, -1)
}

func clipRunes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}
	return text
}
