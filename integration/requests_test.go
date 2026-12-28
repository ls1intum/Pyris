package integration

// This file compares the requests that the two services send to the models. A
// different prompt could change the answers without any visible error.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// findInvalidMessagePart applies the rules of the real providers and returns
// the first violation, or an empty string. A provider refuses a whole
// conversation because of a single wrong part in an earlier message.
func findInvalidMessagePart(path string, body object) string {
	allowed := map[string][]string{"user": {"text", "image_url"}, "assistant": {"text", "refusal"}, "system": {"text"}, "tool": {"text"}}
	messages, _ := body["messages"].([]any)
	if path == "/v1/responses" {
		allowed = map[string][]string{"user": {"input_text", "input_image"}, "assistant": {"output_text", "refusal"}, "system": {"input_text"}, "developer": {"input_text"}}
		messages, _ = body["input"].([]any)
	}
	if len(messages) == 0 {
		return "no messages"
	}
	for i, value := range messages {
		message := value.(object)
		role, _ := message["role"].(string)
		parts, _ := message["content"].([]any)
		for j, value := range parts {
			part := value.(object)
			kind, _ := part["type"].(string)
			if !slices.Contains(allowed[role], kind) || strings.HasSuffix(kind, "text") && part["text"] == "" {
				return fmt.Sprintf("invalid %s part %q at %d.%d", role, kind, i, j)
			}
		}
	}
	return ""
}

// currentTime matches the time that some prompts contain.
var currentTime = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d`)

// withoutHarmlessDifferences removes what does not matter to a model: missing
// and null fields, a list with one text instead of a string, spaces in JSON,
// line breaks and indentation, the current time, and the bytes of a rendered
// page.
func withoutHarmlessDifferences(value any) any {
	switch value := value.(type) {
	case object:
		result := object{}
		for key, field := range value {
			if field == nil || key == "name" && value["role"] == "tool" {
				continue
			}
			result[key] = withoutHarmlessDifferences(field)
			if parts, ok := field.([]any); ok && key == "content" {
				var text []string
				for _, part := range parts {
					if partText, ok := part.(object)["text"].(string); ok {
						text = append(text, partText)
					}
				}
				if len(text) == len(parts) {
					result[key] = withoutHarmlessDifferences(strings.Join(text, "\n"))
				}
			}
		}
		return result
	case []any:
		result := make([]any, len(value))
		for i := range value {
			result[i] = withoutHarmlessDifferences(value[i])
		}
		return result
	case string:
		var decoded any
		if strings.HasPrefix(value, "{") && json.Unmarshal([]byte(value), &decoded) == nil {
			return object{"json": withoutHarmlessDifferences(decoded)}
		}
		if kind, _, ok := strings.Cut(value, ";base64,"); ok {
			return kind
		}
		return strings.Join(strings.Fields(currentTime.ReplaceAllString(value, "NOW")), " ")
	}
	return value
}

// recordModelRequest stores a request and returns the result of
// [findInvalidMessagePart].
func (a *fakeArtemis) recordModelRequest(path string, raw []byte) string {
	var body object
	if err := json.Unmarshal(raw, &body); err != nil {
		return err.Error()
	}
	encoded, _ := json.MarshalIndent(withoutHarmlessDifferences(body), "", " ")
	a.mu.Lock()
	a.modelRequests = append(a.modelRequests, path+"\n"+string(encoded))
	a.mu.Unlock()
	return findInvalidMessagePart(path, body)
}

// takeModelRequests returns the recorded requests and forgets them. They are
// sorted, because the independent requests of a run can arrive in any order.
func (a *fakeArtemis) takeModelRequests() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	requests := a.modelRequests
	a.modelRequests = nil
	slices.Sort(requests)
	return requests
}

// requireSameModelRequests fails the test at the first different line of each
// request.
func requireSameModelRequests(t *testing.T, fromPython, fromGo []string) {
	t.Helper()
	if len(fromPython) == 0 || len(fromPython) != len(fromGo) {
		t.Fatalf("Python sent %d model requests, Go %d", len(fromPython), len(fromGo))
	}
	for i := range fromPython {
		before, after := strings.Split(fromPython[i], "\n"), strings.Split(fromGo[i], "\n")
		for line := range max(len(before), len(after)) {
			pythonLine, goLine := "", ""
			if line < len(before) {
				pythonLine = before[line]
			}
			if line < len(after) {
				goLine = after[line]
			}
			if pythonLine != goLine {
				t.Errorf("request %d (%s) differs at line %d:\nPython %.900s\nGo     %.900s", i, before[0], line, pythonLine, goLine)
				break
			}
		}
	}
}

// writeResponsesReply answers in the form of the Responses API, at once or in
// parts.
func (a *fakeArtemis) writeResponsesReply(w http.ResponseWriter, model, text string, stream bool) {
	message := object{"id": "message", "type": "message", "role": "assistant", "status": "completed",
		"content": []object{{"type": "output_text", "text": text, "annotations": []any{}}}}
	full := object{"id": "response-id", "object": "response", "created_at": 1, "status": "completed", "model": model, "output": []object{message},
		"parallel_tool_calls": true, "tool_choice": "auto", "tools": []any{}, "usage": object{"input_tokens": 13, "output_tokens": 6, "total_tokens": 19,
			"input_tokens_details": object{"cached_tokens": 3}, "output_tokens_details": object{"reasoning_tokens": 0}}}
	if !stream {
		_ = json.NewEncoder(w).Encode(full)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	sequence := 0
	send := func(kind string, fields object) {
		fields["type"], fields["sequence_number"] = kind, sequence
		sequence++
		encoded, _ := json.Marshal(fields)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, encoded)
		w.(http.Flusher).Flush()
	}
	send("response.output_item.added", object{"output_index": 0, "item": object{"id": "message", "type": "message", "role": "assistant", "status": "in_progress", "content": []any{}}})
	send("response.content_part.added", object{"output_index": 0, "content_index": 0, "item_id": "message", "part": object{"type": "output_text", "text": "", "annotations": []any{}}})
	for i, chunk := range []string{text[:10], text[10:]} {
		if i == 1 {
			time.Sleep(550 * time.Millisecond)
		}
		send("response.output_text.delta", object{"output_index": 0, "content_index": 0, "item_id": "message", "delta": chunk, "logprobs": []any{}})
	}
	send("response.output_text.done", object{"output_index": 0, "content_index": 0, "item_id": "message", "text": text, "logprobs": []any{}})
	send("response.output_item.done", object{"output_index": 0, "item": message})
	send("response.completed", object{"response": full})
}

// followUps compares the second question of a chat. The request then contains
// an earlier answer, and each provider accepts that only in its own form.
func followUps(t *testing.T, artemis *fakeArtemis) {
	history := []object{
		{"id": 1, "sender": "USER", "contents": []object{{"textContent": "How does recursion stop?"}}},
		{"id": 2, "sender": "LLM", "contents": []object{{"textContent": "With a **base case**.[cite:L:23:1::]"}}},
		{"id": 3, "sender": "USER", "contents": []object{{"textContent": "And with two calls?"}}},
	}
	for _, name := range []string{"chat", "tutor-suggestion", "struggle-intervention"} {
		for _, variant := range []string{"default", "advanced"} {
			if name == "struggle-intervention" && variant == "advanced" {
				continue
			}
			t.Run(name+"/"+variant, func(t *testing.T) {
				var results []object
				var requests [][]string
				for i, server := range []string{reference, candidate} {
					runID := fmt.Sprintf("follow-%s-%s-%d", name, variant, i)
					body := pipelineRequest(name, runID)
					body["settings"].(object)["variant"] = variant
					body["chatHistory"] = history
					artemis.takeModelRequests()
					frames := runPipeline(t, artemis, server, name, runID, body)
					requests = append(requests, artemis.takeModelRequests())
					results = append(results, summarizeRun(t, frames, name))
				}
				requireEqual(t, results[0], results[1])
				requireSameModelRequests(t, requests[0], requests[1])
			})
		}
	}
}
