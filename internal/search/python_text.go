package search

import (
	"fmt"
	"strings"
	"unicode"
)

func quoteTitle(title string) string {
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

func prefixChars(text string, limit int) string {
	// Match the Python character limit without allocating a rune slice.
	for i := range text {
		if limit == 0 {
			return text[:i]
		}
		limit--
	}
	return text
}
