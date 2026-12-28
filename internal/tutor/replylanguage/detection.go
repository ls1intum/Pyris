package replylanguage

// This file recognizes the language of a text.

import (
	"regexp"
	"unicode"

	"github.com/ls1intum/Pyris/internal/language"
)

// nonProsePatterns match parts that say nothing about the language: code,
// markers and addresses.
var nonProsePatterns = []*regexp.Regexp{
	regexp.MustCompile("(?s:```.*?(```|$))"),
	regexp.MustCompile("`[^`]*`"),
	regexp.MustCompile(`\[cite:[^\]]*\]`),
	regexp.MustCompile(`\[src:\d+\]`),
	regexp.MustCompile(`\]\([^)]*\)`),
	regexp.MustCompile(`https?://[^\s\p{Z}]+`),
}

// detectName returns the name of the language in which text is clearly written,
// or an empty string.
//
// Short texts are often recognized wrongly. "Can you give me a quiz question
// about recursion?" looks like French. Nearly all users write German or
// English, so another language needs at least 80 letters. Otherwise the choice
// is only between these two, and with less than 15 letters there is no result.
func detectName(text string) string {
	for _, pattern := range nonProsePatterns {
		text = pattern.ReplaceAllString(text, " ")
	}
	letters := 0
	for _, char := range text {
		if unicode.IsLetter(char) {
			letters++
		}
	}
	if letters < 15 {
		return ""
	}

	sample := language.NewSample(text)
	if letters >= 80 {
		code, confidence := sample.Classify()
		if confidence >= 0.9 && code != "de" && code != "en" {
			return languageNames[code]
		}
	}
	code, confidence := sample.Classify("de", "en")
	if confidence < 0.9 {
		return ""
	}
	return languageNames[code]
}
