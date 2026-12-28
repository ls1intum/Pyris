package language

import (
	"regexp"
	"strings"
)

var codePattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)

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
