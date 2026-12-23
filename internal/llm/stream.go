package llm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// readEvent consumes a full SSE event, including multiline data. Reading by
// line avoids the Scanner token limit on large tool arguments and images.
func readEvent(reader *bufio.Reader) ([]byte, error) {
	var payload []byte
	for {
		line, err := reader.ReadBytes('\n')
		line = bytes.TrimRight(line, "\r\n")
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			payload = append(payload, bytes.TrimPrefix(data, []byte(" "))...)
			payload = append(payload, '\n')
		}
		if err != nil && err != io.EOF {
			return nil, err // The event is incomplete.
		}
		if (len(line) == 0 || err != nil) && len(payload) > 0 {
			return bytes.TrimSpace(payload), nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func readStream(body io.Reader, r ChatRequest, responses bool) (answer, error) {
	reader := bufio.NewReader(body)
	var a answer
	var text, reasoning strings.Builder
	calls := make(map[int]ToolCall)
	toolTurn := false
	startTools := func() {
		if !toolTurn && r.OnReset != nil {
			r.OnReset()
		}
		toolTurn = true
	}
	emit := func(delta string) {
		if delta != "" && !toolTurn {
			text.WriteString(delta)
			r.OnDelta(delta)
		}
	}
	for {
		raw, err := readEvent(reader)
		if err != nil || string(raw) == "[DONE]" {
			// After its finish reason the answer is complete, even if the
			// connection breaks before the last event.
			if !responses && a.finish != "" {
				break
			}
			if err != nil && err != io.EOF {
				return a, err
			}
			return a, errors.New("model stream ended without a final event")
		}
		if responses {
			var ev struct {
				Type     string
				Delta    json.RawMessage
				Item     struct{ Type string }
				Response *responseOutput
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				return a, err
			}
			switch ev.Type {
			case "response.output_text.delta":
				var delta string
				if err := json.Unmarshal(ev.Delta, &delta); err != nil {
					return a, err
				}
				emit(delta)
			case "response.output_item.added":
				if ev.Item.Type == "function_call" {
					startTools()
				}
			case "response.completed", "response.incomplete", "response.failed":
				if ev.Response == nil {
					return a, ErrIncomplete
				}
				return ev.Response.answer(text.String())
			case "error":
				return a, failedResponse(raw)
			}
			continue
		}
		var chunk completion
		if err := json.Unmarshal(raw, &chunk); err != nil {
			return a, err
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return a, failedResponse(chunk.Error)
		}
		if chunk.Usage != nil {
			a.usage = chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		a.logprobs = append(a.logprobs, choice.Logprobs.Content...)
		if choice.Finish != "" {
			a.finish = choice.Finish
		}
		if choice.Delta.Refusal != "" || a.finish == "content_filter" {
			return a, ErrContentFiltered
		}
		for _, frag := range choice.Delta.Calls {
			startTools()
			call := calls[frag.Index]
			if frag.ID != "" {
				call.ID = frag.ID
			}
			call.Name += frag.Function.Name
			call.Arguments += argumentText(frag.Function.Arguments)
			calls[frag.Index] = call
		}
		reasoning.WriteString(choice.Delta.reasoning())
		emit(choice.Delta.Content)
	}
	a.text, a.reasoning = text.String(), reasoning.String()
	for _, i := range slices.Sorted(maps.Keys(calls)) {
		a.calls = append(a.calls, calls[i])
	}
	return a, nil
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
