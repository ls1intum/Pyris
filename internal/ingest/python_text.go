package ingest

import (
	"fmt"
	"strings"
	"unicode"
)

func pythonString(text string) string {
	quote := '\''
	if strings.ContainsRune(text, '\'') && !strings.ContainsRune(text, '"') {
		quote = '"'
	}
	var representation strings.Builder
	representation.WriteRune(quote)
	for _, r := range text {
		switch {
		case r == quote || r == '\\':
			representation.WriteByte('\\')
			representation.WriteRune(r)
		case r == '\t':
			representation.WriteString(`\t`)
		case r == '\r':
			representation.WriteString(`\r`)
		case r == '\n':
			representation.WriteString(`\n`)
		case unicode.IsPrint(r):
			representation.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&representation, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&representation, `\u%04x`, r)
		default:
			fmt.Fprintf(&representation, `\U%08x`, r)
		}
	}
	representation.WriteRune(quote)
	return representation.String()
}
