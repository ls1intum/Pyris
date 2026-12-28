package language

// This file normalizes language names that models and Whisper return.

import (
	"regexp"
	"strings"
)

// codePattern matches codes such as "en" and "pt-br".
var codePattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)

// ParseCode returns the lower-case code for a text such as "EN", "de." or
// "German". It returns an empty string for anything else. Only German and
// English are known by name.
func ParseCode(text string) string {
	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(text), ".")))
	if codePattern.MatchString(cleaned) {
		return cleaned
	}
	switch cleaned {
	case "english", "englisch":
		return "en"
	case "german", "deutsch":
		return "de"
	default:
		return ""
	}
}
