package llm

// This file translates chat requests and replies for Ollama.

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/google/uuid"
)

// contentParts returns the content of a message as a list of parts. The content
// of a [Message] can be a text or a list.
func contentParts(content any) []any {
	switch value := content.(type) {
	case string:
		return []any{map[string]any{"type": "text", "text": value}}
	case []any:
		return value
	case []map[string]any:
		result := make([]any, len(value))
		for i, part := range value {
			result[i] = part
		}
		return result
	}
	return nil
}

// ollamaParameters returns the body of an Ollama chat request. Ollama has its
// own form for images, for tool calls and for the results of tools. messages
// and format replace the values of request, because the caller has already
// adapted them to the model.
func ollamaParameters(model Model, request ChatRequest, messages []Message, format map[string]any) map[string]any {
	converted := make([]Message, 0, len(messages))
	for _, message := range messages {
		var texts, images []string
		for _, raw := range contentParts(message["content"]) {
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
		next := Message{"role": message["role"], "content": strings.Join(texts, "\n")}
		if len(images) > 0 {
			next["images"] = images
		}
		if calls, ok := message["tool_calls"].([]map[string]any); ok {
			var toolCalls []any
			for _, call := range calls {
				function, _ := call["function"].(map[string]any)
				arguments, _ := function["arguments"].(string)
				var values map[string]any
				if json.Unmarshal([]byte(arguments), &values) == nil {
					toolCalls = append(toolCalls, map[string]any{"function": map[string]any{"name": function["name"], "arguments": values}})
				}
			}
			next["tool_calls"] = toolCalls
		}
		if message["role"] == "tool" && message["name"] != nil {
			next["tool_name"] = message["name"]
		}
		converted = append(converted, next)
	}
	parameters := map[string]any{"model": model.Model, "messages": converted, "stream": request.OnDelta != nil, "options": model.Options}
	if len(request.Tools) > 0 && request.ToolChoice != "none" {
		parameters["tools"] = request.Tools
	}
	if model.Think != nil {
		parameters["think"] = model.Think
	}
	if schema, ok := format["json_schema"].(map[string]any); ok {
		parameters["format"] = schema["schema"]
	} else if format["type"] == "json_object" {
		parameters["format"] = "json"
	}
	return parameters
}

// readOllama reads a reply, which is one JSON object or, in a stream, one
// object per line.
//
// Ollama does not give IDs to tool calls. The function creates them, because
// the rest of Pyris connects a result with its call by the ID.
func readOllama(body io.Reader, request ChatRequest, stream bool) (providerAnswer, error) {
	decoder := json.NewDecoder(body)
	var parsed providerAnswer
	var text strings.Builder
	for {
		var frame struct {
			Message    providerMessage
			Done       bool
			Error      string
			Prompt     json.RawMessage `json:"prompt_eval_count"`
			Completion json.RawMessage `json:"eval_count"`
		}
		if err := decoder.Decode(&frame); err != nil {
			return parsed, err
		}
		if frame.Error != "" {
			return parsed, failedResponse(nil)
		}
		if len(frame.Message.Calls) > 0 && len(parsed.calls) == 0 && request.OnReset != nil {
			request.OnReset()
		}
		for _, tool := range frame.Message.Calls {
			id := tool.ID
			if id == "" {
				id = "call_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
			}
			parsed.calls = append(parsed.calls, ToolCall{id, tool.Function.Name, argumentText(tool.Function.Arguments)})
		}
		if len(parsed.calls) == 0 && frame.Message.Content != "" {
			text.WriteString(frame.Message.Content)
			if stream {
				request.OnDelta(frame.Message.Content)
			}
		}
		if !stream || frame.Done {
			parsed.text = text.String()
			parsed.usage = &providerUsage{Prompt: frame.Prompt, Completion: frame.Completion}
			return parsed, nil
		}
	}
}
