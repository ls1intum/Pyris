package llm

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/google/uuid"
)

func parts(content any) []any {
	switch v := content.(type) {
	case string:
		return []any{map[string]any{"type": "text", "text": v}}
	case []any:
		return v
	case []map[string]any:
		result := make([]any, len(v))
		for i, part := range v {
			result[i] = part
		}
		return result
	}
	return nil
}

func ollamaParams(m Model, r ChatRequest, messages []Message, format map[string]any) map[string]any {
	converted := make([]Message, 0, len(messages))
	for _, msg := range messages {
		var texts, images []string
		for _, raw := range parts(msg["content"]) {
			part, _ := raw.(map[string]any)
			if text, ok := part["text"].(string); ok {
				texts = append(texts, text)
			}
			if image, ok := part["image_url"].(map[string]any); ok {
				value, _ := image["url"].(string)
				if _, data, ok := strings.Cut(value, ";base64,"); ok {
					images = append(images, data)
				}
			}
		}
		next := Message{"role": msg["role"], "content": strings.Join(texts, "\n")}
		if len(images) > 0 {
			next["images"] = images
		}
		if calls, ok := msg["tool_calls"].([]map[string]any); ok {
			var toolCalls []any
			for _, call := range calls {
				fn, _ := call["function"].(map[string]any)
				arguments, _ := fn["arguments"].(string)
				var args map[string]any
				if json.Unmarshal([]byte(arguments), &args) == nil {
					toolCalls = append(toolCalls, map[string]any{"function": map[string]any{"name": fn["name"], "arguments": args}})
				}
			}
			next["tool_calls"] = toolCalls
		}
		if msg["role"] == "tool" && msg["name"] != nil {
			next["tool_name"] = msg["name"]
		}
		converted = append(converted, next)
	}
	params := map[string]any{"model": m.Model, "messages": converted, "stream": r.OnDelta != nil, "options": m.Options}
	if len(r.Tools) > 0 && r.ToolChoice != "none" {
		params["tools"] = r.Tools
	}
	if m.Think != nil {
		params["think"] = m.Think
	}
	if schema, ok := format["json_schema"].(map[string]any); ok {
		params["format"] = schema["schema"]
	} else if format["type"] == "json_object" {
		params["format"] = "json"
	}
	return params
}

func readOllama(body io.Reader, r ChatRequest, stream bool) (answer, error) {
	dec := json.NewDecoder(body)
	var a answer
	var text strings.Builder
	for {
		var frame struct {
			Message    providerMessage
			Done       bool
			Error      string
			Prompt     json.RawMessage `json:"prompt_eval_count"`
			Completion json.RawMessage `json:"eval_count"`
		}
		if err := dec.Decode(&frame); err != nil {
			return a, err
		}
		if frame.Error != "" {
			return a, failedResponse(nil)
		}
		if len(frame.Message.Calls) > 0 && len(a.calls) == 0 && r.OnReset != nil {
			r.OnReset()
		}
		for _, tool := range frame.Message.Calls {
			id := tool.ID
			if id == "" {
				id = "call_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
			}
			a.calls = append(a.calls, ToolCall{id, tool.Function.Name, argumentText(tool.Function.Arguments)})
		}
		if len(a.calls) == 0 && frame.Message.Content != "" {
			text.WriteString(frame.Message.Content)
			if stream {
				r.OnDelta(frame.Message.Content)
			}
		}
		if !stream || frame.Done {
			a.text = text.String()
			a.usage = &providerUsage{Prompt: frame.Prompt, Completion: frame.Completion}
			return a, nil
		}
	}
}
