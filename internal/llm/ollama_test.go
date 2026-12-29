package llm

// This file tests the translation for Ollama.

import (
	"io"
	"net/http"
	"testing"
)

// TestOllamaImagesAndTools protects the form of images, the joined system
// messages and the created ID of a tool call.
func TestOllamaImagesAndTools(t *testing.T) {
	client := newTestClient(t, Model{Type: "ollama", LeadingSystemMessageOnly: true, Think: false}, func(w http.ResponseWriter, r *http.Request) {
		data := requestBody(t, r)
		if r.URL.Path != "/api/chat" || data["think"] != false {
			t.Error("ollama wire format")
		}
		messages := data["messages"].([]any)
		if len(messages) != 3 || messages[0].(map[string]any)["content"] != "a\nb" || messages[2].(map[string]any)["content"] != "[System note]\nlater" ||
			messages[1].(map[string]any)["images"].([]any)[0] != "YWJj" {
			t.Errorf("conversion failed: %#v", messages)
		}
		_, _ = io.WriteString(w, `{"message":{"tool_calls":[{"function":{"name":"lookup","arguments":{"id":7}}}]},"done":true,"prompt_eval_count":17,"eval_count":3}`)
	})
	result, err := client.Chat(t.Context(), ChatRequest{Role: testRole, Messages: []Message{{"role": "system", "content": "a"}, {"role": "system", "content": "b"},
		{"role": "user", "content": []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64,YWJj"}}}}, {"role": "system", "content": "later"}}})
	if err != nil || len(result.Calls) != 1 || result.Calls[0].ID == "" || result.Calls[0].Arguments != `{"id":7}` || result.Usage[0].NumInputTokens != 17 {
		t.Fatalf("ollama result %+v %v", result, err)
	}
}
