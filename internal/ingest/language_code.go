package ingest

import (
	"regexp"
	"strings"
)

var langCode = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)

func normalizedLanguage(text string) string {
	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(text), ".")))
	if langCode.MatchString(cleaned) {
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
