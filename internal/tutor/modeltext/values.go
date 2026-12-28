package modeltext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// looseObject returns the JSON object at the start of text and the text after
// it. Models write real line breaks inside a string, which JSON does not allow.
func CutObject(text string) (object []byte, rest string) {
	depth, inString, isEscaped := 0, false, false
	for i := range len(text) {
		character := text[i]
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

const codeFence = "```"

func UnwrapMarkdown(text string) string {
	text = strings.TrimSpace(text)
	if len(text) >= 2*len(codeFence) && strings.HasPrefix(text, codeFence) && strings.HasSuffix(text, codeFence) {
		text = strings.TrimSuffix(strings.TrimPrefix(text, codeFence), codeFence)
		text = strings.TrimPrefix(text, "markdown")
	}
	return strings.TrimSpace(text)
}

// unwrapJSON also removes a fence that the model never closed.
func UnwrapJSON(text string) string {
	text = strings.TrimSpace(text)
	if inner, hasFence := strings.CutPrefix(text, codeFence); hasFence {
		text = strings.TrimSuffix(strings.TrimPrefix(inner, "json"), codeFence)
	}
	return strings.TrimSpace(text)
}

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

func JSON(value any) string {
	var result bytes.Buffer
	encoder := json.NewEncoder(&result)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(result.String(), "\n")
}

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
