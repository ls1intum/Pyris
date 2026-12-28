package llm

// This file reads an answer that arrives in parts, as server-sent events.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
)

// readEvent returns the data of the next event. An event can have several data
// lines. It returns [io.EOF] when the stream has ended.
//
// It reads line by line without a limit, because a single event can contain the
// arguments of a large tool call.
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

// readStream reads a streamed answer and passes the text to
// [ChatRequest.OnDelta].
//
// responses selects the Responses API, where the last event contains the
// complete reply. In the other API, the parts have to be put together. Text
// that arrives after the first tool call is dropped, and OnReset withdraws the
// text before it.
func readStream(body io.Reader, request ChatRequest, responses bool) (providerAnswer, error) {
	reader := bufio.NewReader(body)
	var parsed providerAnswer
	var text, reasoning strings.Builder
	calls := make(map[int]ToolCall)
	toolTurn := false
	startTools := func() {
		if !toolTurn && request.OnReset != nil {
			request.OnReset()
		}
		toolTurn = true
	}
	emit := func(delta string) {
		if delta != "" && !toolTurn {
			text.WriteString(delta)
			request.OnDelta(delta)
		}
	}
	for {
		raw, err := readEvent(reader)
		// After its finish reason, the answer is complete, even if the
		// connection breaks before the last event.
		if err != nil || string(raw) == "[DONE]" {
			if !responses && parsed.finish != "" {
				break
			}
			if err != nil && err != io.EOF {
				return parsed, err
			}
			return parsed, errors.New("model stream ended without a final event")
		}
		if responses {
			var event struct {
				Type     string
				Delta    json.RawMessage
				Item     struct{ Type string }
				Response *responseOutput
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				return parsed, err
			}
			switch event.Type {
			case "response.output_text.delta":
				var delta string
				if err := json.Unmarshal(event.Delta, &delta); err != nil {
					return parsed, err
				}
				emit(delta)
			case "response.output_item.added":
				if event.Item.Type == "function_call" {
					startTools()
				}
			case "response.completed", "response.incomplete", "response.failed":
				if event.Response == nil {
					return parsed, ErrIncomplete
				}
				return event.Response.answer(text.String())
			case "error":
				return parsed, failedResponse(raw)
			}
			continue
		}
		var chunk completion
		if err := json.Unmarshal(raw, &chunk); err != nil {
			return parsed, err
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return parsed, failedResponse(chunk.Error)
		}
		if chunk.Usage != nil {
			parsed.usage = chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		parsed.logprobs = append(parsed.logprobs, choice.Logprobs.Content...)
		if choice.Finish != "" {
			parsed.finish = choice.Finish
		}
		if choice.Delta.Refusal != "" || parsed.finish == "content_filter" {
			return parsed, ErrContentFiltered
		}
		for _, fragment := range choice.Delta.Calls {
			startTools()
			call := calls[fragment.Index]
			if fragment.ID != "" {
				call.ID = fragment.ID
			}
			call.Name += fragment.Function.Name
			call.Arguments += argumentText(fragment.Function.Arguments)
			calls[fragment.Index] = call
		}
		reasoning.WriteString(choice.Delta.reasoning())
		emit(choice.Delta.Content)
	}
	parsed.text, parsed.reasoning = text.String(), reasoning.String()
	for _, i := range slices.Sorted(maps.Keys(calls)) {
		parsed.calls = append(parsed.calls, calls[i])
	}
	return parsed, nil
}
