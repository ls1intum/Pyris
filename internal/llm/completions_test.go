package llm

// This file tests chat requests with the Chat Completions API: parameters,
// retries, streams and incomplete answers.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

// TestChatCompletionRetryAndUsage protects a complete request: the parameters
// follow the capabilities of the model, a rate limit is retried, the draft is
// reset, and the log probabilities do not contain the reasoning.
func TestChatCompletionRetryAndUsage(t *testing.T) {
	var attempts, reset atomic.Int32
	client := newTestClient(t, Model{Type: "openai_chat", SupportsReasoningEffort: true, ReasoningEffortValues: []string{"low", "high"},
		ReasoningTokenAllowance: 20, SupportsLogprobs: true, SupportsTopLogprobs: true, ExtraBody: map[string]any{"custom": true}}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("wrong endpoint or credentials")
		}
		data := requestBody(t, r)
		if data["custom"] != true || data["max_completion_tokens"] != float64(32) || data["reasoning_effort"] != "low" || data["top_logprobs"] != float64(20) || data["temperature"] != nil {
			t.Errorf("capability handling: %v", data)
		}
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After-Ms", "0")
			w.WriteHeader(429)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hi"},"finish_reason":"stop","logprobs":{"content":[{"token":"private reasoning","logprob":-9},{"token":"hi","logprob":-0.01,"top_logprobs":[{"token":"hello","logprob":-3}]},{"token":"<|return|>","logprob":-5}]}}],"usage":{"prompt_tokens":12,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":3,"cache_write_tokens":4},"cost":0.001,"cost_currency":"USD"}}`)
	})
	temperature := 0.7
	result, err := client.Chat(t.Context(), ChatRequest{Role: testRole, ReasoningEffort: "medium", MaxTokens: 12, Temperature: &temperature, Logprobs: true, TopLogprobs: 100, OnReset: func() { reset.Add(1) }})
	if err != nil || attempts.Load() != 2 || reset.Load() != 1 || result.Text != "hi" {
		t.Fatalf("unexpected result %+v, %v", result, err)
	}
	if len(result.Logprobs) != 1 || result.Logprobs[0].Token != "hi" || result.Logprobs[0].TopLogprobs[0].Token != "hello" {
		t.Fatalf("hidden reasoning in confidence %+v", result.Logprobs)
	}
	usage := result.Usage[0]
	if usage.NumInputTokens != 12 || usage.NumCachedInputTokens != 3 || usage.NumCacheWriteInputTokens != 4 || usage.TotalCostUSD == nil || *usage.TotalCostUSD != .001 {
		t.Fatalf("wrong usage: %+v", usage)
	}
}

// TestChatSSEToolCall protects the assembly of a tool call that arrives in
// parts. The text before the call is withdrawn from the draft.
func TestChatSSEToolCall(t *testing.T) {
	var draft string
	var clears int
	client := newTestClient(t, Model{Type: "openai_chat", ReplayReasoningContent: true}, func(w http.ResponseWriter, r *http.Request) {
		if requestBody(t, r)["stream"] != true {
			t.Error("missing stream parameter")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `: ping

data: {"choices":[{"delta":{"content":"Let me check"}}]}

data: {"choices":[{"delta":{"reasoning_content":"in-run","tool_calls":[{"index":0,"id":"call-id","function":{"name":"get_details","arguments":"{"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}

data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4}}

data: [DONE]

`)
	})
	result, err := client.Chat(t.Context(), ChatRequest{Role: testRole, OnDelta: func(delta string) { draft += delta }, OnReset: func() { clears++ }})
	if err != nil || draft != "Let me check" || clears != 1 || result.Text != draft || len(result.Calls) != 1 || result.Calls[0].Arguments != "{}" || result.Message["reasoning_content"] != "in-run" || result.Usage[0].NumOutputTokens != 4 {
		t.Fatalf("invalid stream: %+v %v", result, err)
	}
}

// TestIncompleteToolCallsNeverRun makes sure that no part of a cut or filtered
// answer is used, and that its tokens are billed anyway.
func TestIncompleteToolCallsNeverRun(t *testing.T) {
	for _, tc := range []struct {
		name, reply       string
		responses, stream bool
		want              error
	}{
		{"length", `{"choices":[{"finish_reason":"length","message":{"tool_calls":[{"id":"a","function":{"name":"call","arguments":"{"}}]}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`, false, false, ErrIncomplete},
		{"incomplete", `{"status":"incomplete","output":[{"type":"function_call","status":"incomplete","name":"call","arguments":"{}","call_id":"c"}],"usage":{"input_tokens":1,"output_tokens":2}}`, true, false, ErrIncomplete},
		{"filtered", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"usage":{"input_tokens":1,"output_tokens":2}}`, true, false, ErrContentFiltered},
		{"filtered-chat", `{"choices":[{"finish_reason":"content_filter","message":{}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`, false, false, ErrContentFiltered},
		{"commentary", `{"status":"incomplete","output":[{"type":"message","status":"completed","phase":"commentary","content":[{"type":"output_text","text":"I will look it up."}]}],"usage":{"input_tokens":1,"output_tokens":2}}`, true, false, ErrIncomplete},
		{"half-answer", `{"status":"incomplete","output":[{"type":"message","status":"completed","content":[{"type":"output_text","text":"One. "}]},{"type":"message","status":"incomplete","content":[{"type":"output_text","text":"Tw"}]}],"usage":{"input_tokens":1,"output_tokens":2}}`, true, false, ErrIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, Model{Type: "openai_chat", UseResponsesAPI: tc.responses}, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, tc.reply) })
			request := ChatRequest{Role: testRole}
			if tc.stream {
				request.OnDelta = func(string) {}
			}
			result, err := client.Chat(t.Context(), request)
			if !errors.Is(err, tc.want) || len(result.Calls) > 0 || result.Message != nil {
				t.Fatalf("invalid partial: %+v %v", result, err)
			}
			if !tc.stream && (len(result.Usage) != 1 || result.Usage[0].NumOutputTokens != 2) {
				t.Error("lost billed failure")
			}
		})
	}
}

// TestExtraBodySampling protects the last word of the operator. extra_body sets
// sampling values for models that must not get the temperature of a pipeline.
func TestExtraBodySampling(t *testing.T) {
	temperature := 0.2
	_, parameters := chatParameters(Model{Type: "openai_chat", ExtraBody: map[string]any{
		"temperature": 0.6, "top_p": 0.95, "chat_template_kwargs": map[string]any{"enable_thinking": true},
	}}, ChatRequest{Temperature: &temperature})
	if parameters["temperature"] != 0.6 || parameters["top_p"] != 0.95 || parameters["chat_template_kwargs"] == nil {
		t.Errorf("sampling values changed: %v", parameters)
	}
}

// TestReasoningFieldNames protects both names of the reasoning field and values
// of another type.
func TestReasoningFieldNames(t *testing.T) {
	for _, tc := range []struct{ message, want string }{
		{`{"reasoning_content":"old"}`, "old"},
		{`{"reasoning":"new"}`, "new"},
		{`{"reasoning":{"effort":"low"}}`, ""},
		{`{"reasoning":null}`, ""},
	} {
		var message providerMessage
		if err := json.Unmarshal([]byte(tc.message), &message); err != nil || message.reasoning() != tc.want {
			t.Errorf("%s: %q, %v", tc.message, message.reasoning(), err)
		}
	}
}
