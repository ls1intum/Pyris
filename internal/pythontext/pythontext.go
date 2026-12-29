package pythontext

// This file contains the whole package. The first functions format single
// values, the last ones split text into lines.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Repr returns text as Python's repr does for a string: in single quotes, or in
// double quotes if text contains a single quote but no double quote. Characters
// that cannot be printed become an escape sequence.
func Repr(text string) string {
	delimiter := '\''
	if strings.ContainsRune(text, '\'') && !strings.ContainsRune(text, '"') {
		delimiter = '"'
	}
	var out strings.Builder
	out.WriteRune(delimiter)
	for _, r := range text {
		switch {
		case r == delimiter || r == '\\':
			out.WriteByte('\\')
			out.WriteRune(r)
		case r == '\n':
			out.WriteString("\\n")
		case r == '\r':
			out.WriteString("\\r")
		case r == '\t':
			out.WriteString("\\t")
		case unicode.IsPrint(r):
			out.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&out, "\\x%02x", r)
		case r <= 0xffff:
			fmt.Fprintf(&out, "\\u%04x", r)
		default:
			fmt.Fprintf(&out, "\\U%08x", r)
		}
	}
	out.WriteRune(delimiter)
	return out.String()
}

// Prefix returns the first limit characters of text, like text[:limit] in
// Python. It counts code points and never cuts one in half. A text that is not
// longer than limit is returned unchanged.
func Prefix(text string, limit int) string {
	// The loop counts characters without a copy of the text.
	for i := range text {
		if limit == 0 {
			return text[:i]
		}
		limit--
	}
	return text
}

// Float returns the shortest notation that still identifies value. A whole
// number gets the ending ".0", which Go would leave out.
//
// The result is the same as in Python between minus one million and one million.
// Beyond that, Go writes an exponent, for example "1e+06", and Python only does
// so from 1e16. The callers pass seconds of a video and points of a test.
func Float(value float64) string {
	text := strconv.FormatFloat(value, 'g', -1, 64)
	if !strings.ContainsAny(text, ".e") {
		text += ".0"
	}
	return text
}

// Value returns the text of an optional value, or "None" if it is missing.
func Value[T any](value *T) string {
	if value == nil {
		return "None"
	}
	return fmt.Sprint(*value)
}

// DateTime returns date as str() of a Python datetime with a time zone, for
// example "2026-04-01 08:00:00+02:00". It has microseconds only if the date has
// a fraction of a second. A missing date gives an empty text.
//
// Go stores nanoseconds, which Python cannot. They are cut off, so a fraction
// below one microsecond gives ".000000".
func DateTime(date *time.Time) string {
	if date == nil {
		return ""
	}
	layout := "2006-01-02 15:04:05-07:00"
	if date.Nanosecond() != 0 {
		layout = "2006-01-02 15:04:05.000000-07:00"
	}
	return date.Format(layout)
}

// Bool returns "True" or "False".
func Bool(value bool) string {
	if value {
		return "True"
	}
	return "False"
}

// LineTerminators are all characters that end a line for Python's
// str.splitlines. Go's own line functions only know the line feed.
const LineTerminators = "\n\r\x0b\x0c\x1c\x1d\x1e\u0085\u2028\u2029"

// linePattern matches one line together with its terminator. A carriage return
// with a line feed counts as one terminator. The last line may end without one.
var linePattern = regexp.MustCompile("[^" + LineTerminators + "]*(?:\r\n|[" + LineTerminators + "]|$)")

// SplitLines returns the lines of text including their terminators, like
// str.splitlines(keepends=True). An empty text has no lines.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	return linePattern.FindAllString(text, -1)
}
