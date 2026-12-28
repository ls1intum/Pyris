package tutor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// looseObject returns the JSON object at the start of text and the text after
// it. Models write real line breaks inside a string, which JSON does not allow.
func looseObject(text string) (object []byte, rest string) {
	depth, quoted, escaped := 0, false, false
	for i := range len(text) {
		ch := text[i]
		if quoted && ch < ' ' {
			object = fmt.Appendf(object, `\u%04x`, ch)
			continue
		}
		object = append(object, ch)
		switch {
		case escaped:
			escaped = false
		case quoted && ch == '\\':
			escaped = true
		case ch == '"':
			quoted = !quoted
		case quoted:
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				return object, text[i+1:]
			}
		}
	}
	return nil, ""
}

const fence = "```"

func unwrapMarkdown(text string) string {
	text = strings.TrimSpace(text)
	if len(text) >= 2*len(fence) && strings.HasPrefix(text, fence) && strings.HasSuffix(text, fence) {
		text = strings.TrimSuffix(strings.TrimPrefix(text, fence), fence)
		text = strings.TrimPrefix(text, "markdown")
	}
	return strings.TrimSpace(text)
}

// unwrapJSON also removes a fence that the model never closed.
func unwrapJSON(text string) string {
	text = strings.TrimSpace(text)
	if inner, fenced := strings.CutPrefix(text, fence); fenced {
		text = strings.TrimSuffix(strings.TrimPrefix(inner, "json"), fence)
	}
	return strings.TrimSpace(text)
}

func scanJSON(text string, accept func(json.RawMessage) bool) bool {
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

func jsonText(value any) string {
	var result bytes.Buffer
	encoder := json.NewEncoder(&result)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(result.String(), "\n")
}

func extractJSONObject(raw string) map[string]json.RawMessage {
	left, right := strings.IndexByte(raw, '{'), strings.LastIndexByte(raw, '}')
	if left < 0 || right <= left {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw[left:right+1]), &fields); err != nil {
		return nil
	}
	return fields
}
