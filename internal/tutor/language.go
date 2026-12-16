package tutor

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/ls1intum/Pyris/internal/language"
)

var languageNames = map[string]string{
	"af": "Afrikaans", "ar": "Arabic", "bg": "Bulgarian", "bn": "Bengali",
	"ca": "Catalan", "cs": "Czech", "cy": "Welsh", "da": "Danish",
	"de": "German", "el": "Greek", "en": "English", "es": "Spanish",
	"et": "Estonian", "fa": "Persian", "fi": "Finnish", "fr": "French",
	"gu": "Gujarati", "he": "Hebrew", "hi": "Hindi", "hr": "Croatian",
	"hu": "Hungarian", "id": "Indonesian", "it": "Italian", "ja": "Japanese",
	"kn": "Kannada", "ko": "Korean", "lt": "Lithuanian", "lv": "Latvian",
	"mk": "Macedonian", "ml": "Malayalam", "mr": "Marathi", "ne": "Nepali",
	"nl": "Dutch", "no": "Norwegian", "pa": "Punjabi", "pl": "Polish",
	"pt": "Portuguese", "ro": "Romanian", "ru": "Russian", "sk": "Slovak",
	"sl": "Slovenian", "so": "Somali", "sq": "Albanian", "sv": "Swedish",
	"sw": "Swahili", "ta": "Tamil", "te": "Telugu", "th": "Thai",
	"tl": "Tagalog", "tr": "Turkish", "uk": "Ukrainian", "ur": "Urdu",
	"vi": "Vietnamese", "zh-cn": "Chinese", "zh-tw": "Chinese",
}

func courseLanguageName(value string) string {
	switch code := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(value), "."))); code {
	case "englisch", "english":
		return "English"
	case "deutsch", "german":
		return "German"
	default:
		return languageNames[code]
	}
}

func artemisLanguageName(code string) string {
	if code == "de" {
		return "German"
	}
	return "English"
}

type languageTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func replyLanguage(answer, latestUser string, history []languageTurn, setting string) string {
	if language := turnLanguage(answer, latestUser); language != "" {
		return language
	}
	return previousReplyLanguage(history, setting)
}

func previousReplyLanguage(history []languageTurn, setting string) string {
	previousUser := len(history) - 1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != "ASSISTANT" {
			continue
		}
		previousUser = min(previousUser, i-1)
		for previousUser >= 0 && history[previousUser].Role != "USER" {
			previousUser--
		}
		var userText string
		if previousUser >= 0 {
			userText = history[previousUser].Text
		}
		if language := turnLanguage(history[i].Text, userText); language != "" {
			return language
		}
	}
	return artemisLanguageName(setting)
}

func turnLanguage(answer, latestUser string) string {
	if language := detectLanguageName(answer); language != "" {
		return language
	}
	if answer != "" && latestUser != "" {
		return detectLanguageName(latestUser + "\n" + answer)
	}
	return ""
}

var nonProse = []*regexp.Regexp{
	regexp.MustCompile("(?s:```.*?(```|$))"),
	regexp.MustCompile("`[^`]*`"),
	regexp.MustCompile(`\[cite:[^\]]*\]`),
	regexp.MustCompile(`\[src:\d+\]`),
	regexp.MustCompile(`\]\([^)]*\)`),
	regexp.MustCompile(`https?://[^\s\p{Z}]+`),
}

func detectLanguageName(text string) string {
	for _, pattern := range nonProse {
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

	sample := language.Prepare(text)
	// German and English are the two Artemis languages. Only long prose
	// can override that prior with another language.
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
