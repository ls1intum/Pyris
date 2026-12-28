package pythontext

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func Repr(title string) string {
	delimiter := '\''
	if strings.ContainsRune(title, '\'') && !strings.ContainsRune(title, '"') {
		delimiter = '"'
	}
	var out strings.Builder
	out.WriteRune(delimiter)
	for _, r := range title {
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

func Prefix(text string, limit int) string {
	// Match the Python character limit without allocating a rune slice.
	for i := range text {
		if limit == 0 {
			return text[:i]
		}
		limit--
	}
	return text
}

func Float(value float64) string {
	text := strconv.FormatFloat(value, 'g', -1, 64)
	if !strings.ContainsAny(text, ".e") {
		text += ".0"
	}
	return text
}

func Value[T any](value *T) string {
	if value == nil {
		return "None"
	}
	return fmt.Sprint(*value)
}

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

func Bool(value bool) string {
	if value {
		return "True"
	}
	return "False"
}

// Match str.splitlines(keepends=True), including CRLF and files without a final newline.
const LineTerminators = "\n\r\x0b\x0c\x1c\x1d\x1e\u0085\u2028\u2029"

var linePattern = regexp.MustCompile("[^" + LineTerminators + "]*(?:\r\n|[" + LineTerminators + "]|$)")

func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	return linePattern.FindAllString(text, -1)
}
