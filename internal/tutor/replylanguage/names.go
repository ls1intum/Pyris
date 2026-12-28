package replylanguage

// This file contains the names of languages.

import "strings"

// languageNames contains the English name for every code that internal/language
// can return.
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

// Name returns the English name for a stored language, or an empty string if it
// is unknown. Old rows contain names such as "Deutsch." instead of codes.
func Name(value string) string {
	switch code := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(value), "."))); code {
	case "englisch", "english":
		return "English"
	case "deutsch", "german":
		return "German"
	default:
		return languageNames[code]
	}
}

// settingName returns the name for the language setting of a user. Artemis has
// German and English.
func settingName(code string) string {
	if code == "de" {
		return "German"
	}
	return "English"
}
