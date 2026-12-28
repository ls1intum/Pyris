package llm

// This file tests the Responses API.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

// TestResponsesMessageContent protects the form of each role. When an earlier
// answer was sent as input_text, the second question of a chat failed.
func TestResponsesMessageContent(t *testing.T) {
	image := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64,YWJj", "detail": "high"}}
	call := []map[string]any{{"id": "c", "type": "function", "function": map[string]any{"name": "lookup", "arguments": "{}"}}}
	input := responsesInput([]Message{
		{"role": "system", "content": "Rules"},
		{"role": "user", "content": []any{image, map[string]any{"type": "text", "text": "What is this?"}}},
		{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "A "}, map[string]any{"type": "text", "text": "graph."}}},
		{"role": "assistant", "content": "Let me check.", "tool_calls": call},
		{"role": "assistant", "content": "", "tool_calls": call},
	}, true)
	got, _ := json.Marshal(input)
	const want = `[{"content":"Rules","role":"system"},` +
		`{"content":[{"text":"What is this?","type":"input_text"},{"detail":"high","image_url":"data:image/jpeg;base64,YWJj","type":"input_image"}],"role":"user"},` +
		`{"content":"A graph.","role":"assistant"},` +
		`{"content":"Let me check.","role":"assistant"},{"arguments":"{}","call_id":"c","name":"lookup","type":"function_call"},` +
		`{"arguments":"{}","call_id":"c","name":"lookup","type":"function_call"}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestResponsesReplayAndAzureTransport protects a run with a tool on Azure: the
// address, the changed form of the tool, and the reasoning that comes back
// before the result.
func TestResponsesReplayAndAzureTransport(t *testing.T) {
	var count atomic.Int32
	client := newTestClient(t, Model{Type: "azure_chat", AzureDeployment: "deployment-name", UseResponsesAPI: true, ReplayReasoningItems: true,
		SupportsToolChoice: true, SupportsStructuredOutput: true}, func(w http.ResponseWriter, r *http.Request) {
		sent := requestBody(t, r)
		if r.URL.String() != "/openai/v1/responses" || r.Header.Get("api-key") != "fixture-key" || sent["model"] != "deployment-name" || sent["store"] != false {
			t.Error("wrong Azure v1 wiring")
		}
		if count.Add(1) == 1 {
			tool := sent["tools"].([]any)[0].(map[string]any)
			if tool["name"] != "lookup" || tool["type"] != "function" || tool["function"] != nil {
				t.Errorf("tool conversion: %#v", tool)
			}
			_, _ = io.WriteString(w, `{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"},{"type":"function_call","name":"lookup","arguments":"{}","call_id":"id"}]}`)
			return
		}
		input := sent["input"].([]any)
		if len(input) != 3 || input[0].(map[string]any)["encrypted_content"] != "opaque" || input[2].(map[string]any)["call_id"] != "id" {
			t.Errorf("replay changed: %#v", input)
		}
		if sent["text"].(map[string]any)["format"].(map[string]any)["name"] != "Answer" {
			t.Error("missing structured response")
		}
		_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":22,\"output_tokens\":3}}}\n\n")
	})
	result, err := client.Chat(t.Context(), ChatRequest{Role: testRole, Tools: []map[string]any{{"function": map[string]any{"name": "lookup"}, "type": "function"}}})
	if err != nil || len(result.Calls) != 1 {
		t.Fatalf("missing call: %v", err)
	}
	var streamed string
	next, err := client.Chat(t.Context(), ChatRequest{Role: testRole, Messages: []Message{result.Message, {"role": "tool", "tool_call_id": "id", "content": "42"}},
		ResponseFormat: map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "Answer", "schema": map[string]any{"type": "object"}}},
		OnDelta:        func(delta string) { streamed += delta }})
	if err != nil || next.Text != "ok" || streamed != "ok" || next.Usage[0].NumInputTokens != 22 {
		t.Fatalf("bad completion %+v %v", next, err)
	}
}
