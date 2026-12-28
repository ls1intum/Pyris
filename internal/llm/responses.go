package llm

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

type responseOutput struct {
	Status     string            `json:"status"`
	Usage      *providerUsage    `json:"usage"`
	Output     []json.RawMessage `json:"output"`
	Incomplete struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Text  string          `json:"output_text"`
	Error json.RawMessage `json:"error"`
}

func (o responseOutput) answer(fallback string) (answer, error) {
	a := answer{usage: o.Usage, finish: o.Status, items: o.Output}
	if o.Incomplete.Reason == "content_filter" {
		return a, ErrContentFiltered
	}
	if o.Status == "failed" || o.Status == "cancelled" {
		return a, failedResponse(o.Error)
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
			return a, err
		}
		switch item.Type {
		case "function_call":
			if !complete || item.Status != "" && item.Status != "completed" {
				return a, ErrIncomplete
			}
			a.calls = append(a.calls, ToolCall{item.ID, item.Name, argumentText(item.Arguments)})
		case "message":
			// A response that stopped early is usable only if its answer was
			// written to the end. Commentary announces more work.
			if !complete && item.Phase == "commentary" {
				continue
			}
			if !complete && item.Status != "completed" {
				return a, ErrIncomplete
			}
			for _, part := range item.Content {
				if part.Type == "refusal" {
					return a, ErrContentFiltered
				}
				if part.Type == "output_text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	a.text = text.String()
	if !complete && a.text == "" {
		return a, ErrIncomplete
	}
	if a.text == "" {
		a.text = o.Text
	}
	if a.text == "" && len(a.calls) == 0 {
		a.text = fallback
	}
	return a, nil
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
