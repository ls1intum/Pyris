package llm

// This file reads replies of the Responses API and converts messages for it.

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// responseOutput is a reply of the Responses API.
type responseOutput struct {
	Status string         `json:"status"`
	Usage  *providerUsage `json:"usage"`
	// Output contains messages, tool calls and reasoning in the order in which
	// the model wrote them. The items stay raw, because they are sent back
	// unchanged.
	Output     []json.RawMessage `json:"output"`
	Incomplete struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	// Text is the joined text that some servers add. It is only used if Output
	// has none.
	Text  string          `json:"output_text"`
	Error json.RawMessage `json:"error"`
}

// answer converts a complete reply. fallback is the text that was already
// streamed. It is used if the final event does not repeat the text.
//
// A reply that stopped early is only accepted if its last message was written
// to the end.
func (o responseOutput) answer(fallback string) (providerAnswer, error) {
	parsed := providerAnswer{usage: o.Usage, finish: o.Status, items: o.Output}
	if o.Incomplete.Reason == "content_filter" {
		return parsed, ErrContentFiltered
	}
	if o.Status == "failed" || o.Status == "cancelled" {
		return parsed, failedResponse(o.Error)
	}
	var text strings.Builder
	complete := o.Status == "" || o.Status == "completed"
	for _, raw := range o.Output {
		var item struct {
			Type, Status, Name, Phase string
			ID                        string `json:"call_id"`
			Arguments                 json.RawMessage
			Content                   []struct{ Type, Text string }
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return parsed, err
		}
		switch item.Type {
		case "function_call":
			if !complete || item.Status != "" && item.Status != "completed" {
				return parsed, ErrIncomplete
			}
			parsed.calls = append(parsed.calls, ToolCall{item.ID, item.Name, argumentText(item.Arguments)})
		case "message":
			// A response that stopped early is usable only if its answer was
			// written to the end. Commentary announces more work.
			if !complete && item.Phase == "commentary" {
				continue
			}
			if !complete && item.Status != "completed" {
				return parsed, ErrIncomplete
			}
			for _, part := range item.Content {
				if part.Type == "refusal" {
					return parsed, ErrContentFiltered
				}
				if part.Type == "output_text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	parsed.text = text.String()
	if !complete && parsed.text == "" {
		return parsed, ErrIncomplete
	}
	if parsed.text == "" {
		parsed.text = o.Text
	}
	if parsed.text == "" && len(parsed.calls) == 0 {
		parsed.text = fallback
	}
	return parsed, nil
}

// responsesInput converts messages to the input of the Responses API.
//
// If replay is true, an answer with tool calls is replaced by the items that
// the provider sent. They contain the encrypted reasoning, which the model
// needs after the tools have run. Sending the items and the rebuilt tool calls
// together would be an error.
func responsesInput(messages []Message, replay bool) []any {
	var input []any
	for _, message := range messages {
		if message["role"] == "tool" {
			input = append(input, Message{"type": "function_call_output", "call_id": message["tool_call_id"], "output": message["content"]})
			continue
		}
		if items, ok := message["provider_items"].([]json.RawMessage); ok && replay && len(items) > 0 {
			for _, item := range items {
				input = append(input, item)
			}
			continue
		}
		if content := responsesContent(message["content"]); content != nil {
			input = append(input, Message{"role": message["role"], "content": content})
		}
		if calls, ok := message["tool_calls"].([]map[string]any); ok {
			for _, call := range calls {
				function, _ := call["function"].(map[string]any)
				input = append(input, Message{"type": "function_call", "call_id": call["id"], "name": function["name"], "arguments": function["arguments"]})
			}
		}
	}
	return input
}

// responsesContent converts the content of a message, or returns nil if there
// is none.
//
// Plain text is sent as a string, which the API accepts for every role. It
// refuses the type input_text in an earlier answer of the assistant.
func responsesContent(content any) any {
	var texts []string
	var typed []any
	for _, raw := range contentParts(content) {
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
