package modeltext

// This file finds values in the text of a model and writes values for it.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// CutObject returns the JSON object at the beginning of text and the text after
// it. text must begin with a brace. Real line breaks in a string are corrected,
// because JSON does not allow them. Without an end, both results are empty.
func CutObject(text string) (object []byte, rest string) {
	depth, inString, isEscaped := 0, false, false
	for i := range len(text) {
		character := text[i]
		// JSON allows a line break only as an escape sequence.
		if inString && character < ' ' {
			object = fmt.Appendf(object, `\u%04x`, character)
			continue
		}
		object = append(object, character)
		switch {
		case isEscaped:
			isEscaped = false
		case inString && character == '\\':
			isEscaped = true
		case character == '"':
			inString = !inString
		case inString:
		case character == '{':
			depth++
		case character == '}':
			depth--
			if depth == 0 {
				return object, text[i+1:]
			}
		}
	}
	return nil, ""
}

// codeFence begins and ends a block of code in Markdown.
const codeFence = "```"

// UnwrapMarkdown removes a fence around the whole text.
func UnwrapMarkdown(text string) string {
	text = strings.TrimSpace(text)
	if len(text) >= 2*len(codeFence) && strings.HasPrefix(text, codeFence) && strings.HasSuffix(text, codeFence) {
		text = strings.TrimSuffix(strings.TrimPrefix(text, codeFence), codeFence)
		text = strings.TrimPrefix(text, "markdown")
	}
	return strings.TrimSpace(text)
}

// UnwrapJSON removes a fence around JSON, also if the model did not close it.
func UnwrapJSON(text string) string {
	text = strings.TrimSpace(text)
	if inner, hasFence := strings.CutPrefix(text, codeFence); hasFence {
		text = strings.TrimSuffix(strings.TrimPrefix(inner, "json"), codeFence)
	}
	return strings.TrimSpace(text)
}

// ScanJSON passes every JSON object and array in text to accept until it
// returns true, and reports whether this has happened. Values inside of a
// rejected value are not tried separately.
func ScanJSON(text string, accept func(json.RawMessage) bool) bool {
	for {
		start := strings.IndexAny(text, "{[")
		if start < 0 {
			return false
		}
		text = text[start:]
		decoder := json.NewDecoder(strings.NewReader(text))
		var value json.RawMessage
		if err := decoder.Decode(&value); err == nil {
			if accept(value) {
				return true
			}
			text = text[decoder.InputOffset():]
		} else {
			text = text[1:]
		}
	}
}

// JSON returns a value as JSON for a prompt or a stored text. Characters such
// as < stay readable. It returns an empty string if the value cannot be
// encoded.
func JSON(value any) string {
	var result bytes.Buffer
	encoder := json.NewEncoder(&result)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(result.String(), "\n")
}

// OuterObject returns the fields of the object between the first and the last
// brace, or nil.
func OuterObject(text string) map[string]json.RawMessage {
	left, right := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if left < 0 || right <= left {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text[left:right+1]), &fields); err != nil {
		return nil
	}
	return fields
}
