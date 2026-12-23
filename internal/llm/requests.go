package llm

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/config"
)

// OpenAI grants a separate reasoning budget only on some deployments. Each
// model declares the efforts it accepts. Ties choose the lower cost effort.
func effort(m Model, requested string) string {
	if !m.SupportsReasoningEffort {
		return ""
	}
	if requested == "" {
		requested = m.ReasoningEffort
	}
	if requested == "" || len(m.ReasoningEffortValues) == 0 || slices.Contains(m.ReasoningEffortValues, requested) {
		return requested
	}
	position := slices.Index(config.Efforts, requested)
	best, distance := "", len(config.Efforts)+1
	for i, candidate := range config.Efforts {
		delta := max(i-position, position-i)
		if delta < distance && slices.Contains(m.ReasoningEffortValues, candidate) {
			best, distance = candidate, delta
		}
	}
	return best
}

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

func leadingOnly(messages []Message) []Message {
	var result []Message
	leading, hasUser := true, false
	for _, msg := range messages {
		if msg["role"] != "system" {
			leading = false
			hasUser = hasUser || msg["role"] == "user"
			result = append(result, msg)
			continue
		}
		if !leading {
			content := append(parts("[System note]"), parts(msg["content"])...)
			result = append(result, Message{"role": "user", "content": content})
			hasUser = true
		} else if len(result) > 0 {
			content := append(slices.Clone(parts(result[0]["content"])), parts(msg["content"])...)
			result[0] = Message{"role": "system", "content": content}
		} else {
			result = append(result, msg)
		}
	}
	if !hasUser && len(result) > 0 && result[0]["role"] == "system" {
		result[0] = Message{"role": "user", "content": result[0]["content"]}
	}
	return result
}

func chatParams(m Model, r ChatRequest) (string, map[string]any) {
	messages, format := r.Messages, r.ResponseFormat
	if format["type"] == "json_schema" && !m.SupportsStructuredOutput {
		schema, _ := format["json_schema"].(map[string]any)
		data, _ := json.Marshal(schema["schema"])
		messages = append(slices.Clone(messages), Message{"role": "system", "content": "Return only a JSON object matching this schema: " + string(data)})
		format = map[string]any{"type": "json_object"}
	}
	if m.LeadingSystemMessageOnly && !m.UseResponsesAPI {
		messages = leadingOnly(messages)
	}
	if m.Type == "ollama" {
		return "chat", ollamaParams(m, r, messages, format)
	}
	route := "chat/completions"
	params := map[string]any{"model": m.Model}
	if r.Temperature != nil && m.SupportsTemperature {
		params["temperature"] = *r.Temperature
	}
	if len(r.Tools) > 0 && (r.ToolChoice != "none" || m.SupportsToolChoice) {
		params["tools"] = r.Tools
		if r.ToolChoice != "" && m.SupportsToolChoice {
			params["tool_choice"] = r.ToolChoice
		}
	}
	if r.OnDelta != nil {
		params["stream"] = true
	}
	reasoning := effort(m, r.ReasoningEffort)
	if m.UseResponsesAPI {
		route = "responses"
		if m.Type == "azure_chat" {
			params["model"] = m.AzureDeployment
		}
		params["input"] = responsesInput(messages, m.ReplayReasoningItems)
		params["store"] = false
		if m.ReplayReasoningItems {
			params["include"] = []string{"reasoning.encrypted_content"}
		}
		if reasoning != "" {
			params["reasoning"] = map[string]string{"effort": reasoning}
		}
		if r.MaxTokens > 0 {
			params["max_output_tokens"] = r.MaxTokens + m.ReasoningTokenAllowance
		}
		if len(format) > 0 {
			if format["type"] == "json_schema" {
				schema, _ := format["json_schema"].(map[string]any)
				format = maps.Clone(schema)
				if format == nil {
					format = make(map[string]any)
				}
				format["type"] = "json_schema"
			}
			params["text"] = map[string]any{"format": format}
		}
		if params["tools"] != nil {
			tools := make([]map[string]any, 0, len(r.Tools))
			for _, t := range r.Tools {
				if fn, ok := t["function"].(map[string]any); ok {
					flat := maps.Clone(fn)
					flat["type"] = "function"
					tools = append(tools, flat)
				} else {
					tools = append(tools, t)
				}
			}
			params["tools"] = tools
		}
	} else {
		params["messages"] = messages
		if reasoning != "" {
			params["reasoning_effort"] = reasoning
		}
		if r.MaxTokens > 0 {
			params["max_completion_tokens"] = r.MaxTokens + m.ReasoningTokenAllowance
		}
		if len(format) > 0 {
			params["response_format"] = format
		}
		if r.OnDelta != nil {
			params["stream_options"] = map[string]bool{"include_usage": true}
		}
		if r.Logprobs && m.SupportsLogprobs {
			params["logprobs"] = true
			if r.TopLogprobs > 0 && m.SupportsTopLogprobs {
				params["top_logprobs"] = min(20, r.TopLogprobs)
			}
		}
	}
	maps.Copy(params, m.ExtraBody)
	return route, params
}

// Reasoning items are per-run provider state. They are replayed in their
// original order exactly once, in place of reconstructing tool calls.
func responsesInput(messages []Message, replay bool) []any {
	var input []any
	for _, m := range messages {
		if m["role"] == "tool" {
			input = append(input, Message{"type": "function_call_output", "call_id": m["tool_call_id"], "output": m["content"]})
			continue
		}
		if items, ok := m["provider_items"].([]json.RawMessage); ok && replay && len(items) > 0 {
			for _, item := range items {
				input = append(input, item)
			}
			continue
		}
		if content := responsesContent(m["content"]); content != nil {
			input = append(input, Message{"role": m["role"], "content": content})
		}
		if calls, ok := m["tool_calls"].([]map[string]any); ok {
			for _, call := range calls {
				fn, _ := call["function"].(map[string]any)
				input = append(input, Message{"type": "function_call", "call_id": call["id"], "name": fn["name"], "arguments": fn["arguments"]})
			}
		}
	}
	return input
}

// Text alone is sent as a plain string, which the API accepts for every role.
// It rejects a typed input_text part in an earlier assistant answer.
func responsesContent(content any) any {
	var texts []string
	var typed []any
	for _, raw := range parts(content) {
		part, _ := raw.(map[string]any)
		if image, ok := part["image_url"].(map[string]any); ok {
			typed = append(typed, Message{"type": "input_image", "image_url": image["url"], "detail": cmp.Or(image["detail"], any("auto"))})
		} else if text, _ := part["text"].(string); text != "" {
			texts = append(texts, text)
		}
	}
	if len(typed) == 0 {
		if len(texts) == 0 {
			return nil
		}
		return strings.Join(texts, "")
	}
	for i, text := range texts {
		typed = slices.Insert(typed, i, any(Message{"type": "input_text", "text": text}))
	}
	return typed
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
