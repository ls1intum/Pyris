package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
)

var role = Role{Pipeline: "test", Name: "chat"}

func provider(t *testing.T, m Model, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	cfg := config.Defaults()
	m.BaseURL = s.URL + "/v1"
	m.Endpoint = s.URL
	m.Host = s.URL
	m.APIKey = "fixture-key" // pragma: allowlist secret
	m.ID = "deployment"
	m.Model = "test-model"
	cfg.Transcription.WhisperModel = m.ID
	cfg.Models[m.ID] = m
	cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{
		role.Pipeline: {"default": {role.Name: {Local: m.ID, Cloud: m.ID}}},
	}
	return New(&cfg, s.Client())
}

func body(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		t.Error(err)
	}
	return data
}

func TestChatCompletionRetryAndUsage(t *testing.T) {
	var attempts, reset atomic.Int32
	c := provider(t, Model{Type: "openai_chat", SupportsReasoningEffort: true, ReasoningEffortValues: []string{"low", "high"},
		ReasoningTokenAllowance: 20, SupportsLogprobs: true, SupportsTopLogprobs: true, ExtraBody: map[string]any{"custom": true}}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("wrong endpoint or credentials")
		}
		data := body(t, r)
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
	temp := 0.7
	a, err := c.Chat(t.Context(), ChatRequest{Role: role, ReasoningEffort: "medium", MaxTokens: 12, Temperature: &temp, Logprobs: true, TopLogprobs: 100, OnReset: func() { reset.Add(1) }})
	if err != nil || attempts.Load() != 2 || reset.Load() != 1 || a.Text != "hi" {
		t.Fatalf("unexpected result %+v, %v", a, err)
	}
	if len(a.Logprobs) != 1 || a.Logprobs[0].Token != "hi" || a.Logprobs[0].TopLogprobs[0].Token != "hello" {
		t.Fatalf("hidden reasoning in confidence %+v", a.Logprobs)
	}
	u := a.Usage[0]
	if u.NumInputTokens != 12 || u.NumCachedInputTokens != 3 || u.NumCacheWriteInputTokens != 4 || u.TotalCostUSD == nil || *u.TotalCostUSD != .001 {
		t.Fatalf("wrong usage: %+v", u)
	}
}

func TestChatSSEToolCall(t *testing.T) {
	var draft string
	var clears int
	c := provider(t, Model{Type: "openai_chat", ReplayReasoningContent: true}, func(w http.ResponseWriter, r *http.Request) {
		if body(t, r)["stream"] != true {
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
	result, err := c.Chat(t.Context(), ChatRequest{Role: role, OnDelta: func(delta string) { draft += delta }, OnReset: func() { clears++ }})
	if err != nil || draft != "Let me check" || clears != 1 || result.Text != draft || len(result.Calls) != 1 || result.Calls[0].Arguments != "{}" || result.Message["reasoning_content"] != "in-run" || result.Usage[0].NumOutputTokens != 4 {
		t.Fatalf("invalid stream: %+v %v", result, err)
	}
}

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
		{"no-end-event", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"unfinished\"}\n\n", true, true, ErrIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := provider(t, Model{Type: "openai_chat", UseResponsesAPI: tc.responses}, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, tc.reply) })
			req := ChatRequest{Role: role}
			if tc.stream {
				req.OnDelta = func(string) {}
			}
			result, err := c.Chat(t.Context(), req)
			if !errors.Is(err, tc.want) || len(result.Calls) > 0 || result.Message != nil {
				t.Fatalf("invalid partial: %+v %v", result, err)
			}
			if !tc.stream && (len(result.Usage) != 1 || result.Usage[0].NumOutputTokens != 2) {
				t.Error("lost billed failure")
			}
		})
	}
}

func TestResponsesReplayAndAzureTransport(t *testing.T) {
	var count atomic.Int32
	c := provider(t, Model{Type: "azure_chat", AzureDeployment: "deployment-name", UseResponsesAPI: true, ReplayReasoningItems: true,
		SupportsToolChoice: true, SupportsStructuredOutput: true}, func(w http.ResponseWriter, r *http.Request) {
		b := body(t, r)
		if r.URL.String() != "/openai/v1/responses" || r.Header.Get("api-key") != "fixture-key" || b["model"] != "deployment-name" || b["store"] != false {
			t.Error("wrong Azure v1 wiring")
		}
		if count.Add(1) == 1 {
			tool := b["tools"].([]any)[0].(map[string]any)
			if tool["name"] != "lookup" || tool["type"] != "function" || tool["function"] != nil {
				t.Errorf("tool conversion: %#v", tool)
			}
			_, _ = io.WriteString(w, `{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"},{"type":"function_call","name":"lookup","arguments":"{}","call_id":"id"}]}`)
			return
		}
		input := b["input"].([]any)
		if len(input) != 3 || input[0].(map[string]any)["encrypted_content"] != "opaque" || input[2].(map[string]any)["call_id"] != "id" {
			t.Errorf("replay changed: %#v", input)
		}
		if b["text"].(map[string]any)["format"].(map[string]any)["name"] != "Answer" {
			t.Error("missing structured response")
		}
		_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":22,\"output_tokens\":3}}}\n\n")
	})
	result, err := c.Chat(t.Context(), ChatRequest{Role: role, Tools: []map[string]any{{"function": map[string]any{"name": "lookup"}, "type": "function"}}})
	if err != nil || len(result.Calls) != 1 {
		t.Fatalf("missing call: %v", err)
	}
	var streamed string
	next, err := c.Chat(t.Context(), ChatRequest{Role: role, Messages: []Message{result.Message, {"role": "tool", "tool_call_id": "id", "content": "42"}},
		ResponseFormat: map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "Answer", "schema": map[string]any{"type": "object"}}},
		OnDelta:        func(s string) { streamed += s }})
	if err != nil || next.Text != "ok" || streamed != "ok" || next.Usage[0].NumInputTokens != 22 {
		t.Fatalf("bad completion %+v %v", next, err)
	}
}

func TestOllamaImagesAndTools(t *testing.T) {
	c := provider(t, Model{Type: "ollama", LeadingSystemMessageOnly: true, Think: false}, func(w http.ResponseWriter, r *http.Request) {
		data := body(t, r)
		if r.URL.Path != "/api/chat" || data["think"] != false {
			t.Error("ollama wire format")
		}
		msgs := data["messages"].([]any)
		if len(msgs) != 3 || msgs[0].(map[string]any)["content"] != "a\nb" || msgs[2].(map[string]any)["content"] != "[System note]\nlater" ||
			msgs[1].(map[string]any)["images"].([]any)[0] != "YWJj" {
			t.Errorf("conversion failed: %#v", msgs)
		}
		_, _ = io.WriteString(w, `{"message":{"tool_calls":[{"function":{"name":"lookup","arguments":{"id":7}}}]},"done":true,"prompt_eval_count":17,"eval_count":3}`)
	})
	result, err := c.Chat(t.Context(), ChatRequest{Role: role, Messages: []Message{{"role": "system", "content": "a"}, {"role": "system", "content": "b"},
		{"role": "user", "content": []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64,YWJj"}}}}, {"role": "system", "content": "later"}}})
	if err != nil || len(result.Calls) != 1 || result.Calls[0].ID == "" || result.Calls[0].Arguments != `{"id":7}` || result.Usage[0].NumInputTokens != 17 {
		t.Fatalf("ollama result %+v %v", result, err)
	}
}

func TestProviderErrorHandling(t *testing.T) {
	for _, status := range []int{400, 401, 403, 429, 500} {
		var attempts atomic.Int32
		c := provider(t, Model{Type: "openai_chat"}, func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.Header().Set("Retry-After", "35")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "private data")
		})
		_, err := c.Chat(t.Context(), ChatRequest{Role: role})
		if err == nil || strings.Contains(err.Error(), "private") || attempts.Load() != 1 {
			t.Errorf("unexpected retry policy for %d", status)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	c := provider(t, Model{Type: "openai_chat"}, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	_, err := c.Chat(ctx, ChatRequest{Role: role, OnReset: cancel})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	if delay := retryAfter(http.Header{"Retry-After-Ms": {"250"}, "Retry-After": {"10"}}); delay != 250*time.Millisecond {
		t.Fatal(delay)
	}
}

func TestEmbeddingBatches(t *testing.T) {
	c := provider(t, Model{Type: "openai_embedding", RetrievalInstruction: "Q: "}, func(w http.ResponseWriter, r *http.Request) {
		b := body(t, r)
		if !reflect.DeepEqual(b["input"], []any{"Q: first", "Q: second"}) {
			t.Error(b["input"])
		}
		_, _ = io.WriteString(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
	})
	texts := []string{"first", "second"}
	got, err := c.Embed(t.Context(), role, texts, true)
	if err != nil || !reflect.DeepEqual(got, [][]float32{{1, 0}, {0, 1}}) || texts[0] != "first" {
		t.Fatalf("raw embedding %v %v", got, err)
	}
	azure := provider(t, Model{Type: "azure_embedding", AzureDeployment: "emb", APIVersion: "v1"}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/openai/deployments/emb/embeddings?api-version=v1" || r.Header.Get("api-key") != "fixture-key" {
			t.Error("wrong embedding route")
		}
		ids := body(t, r)["input"].([]any)
		if len(ids) != 2 || len(ids[0].([]any)) != 8191 || len(ids[1].([]any)) != 2 {
			t.Errorf("unexpected token split: %d chunks", len(ids))
		}
		_, _ = io.WriteString(w, `{"data":[{"embedding":[1,0]},{"embedding":[0,1]}]}`)
	})
	got, err = azure.Embed(t.Context(), role, []string{strings.Repeat(" hello", 8193)}, false)
	if err != nil || len(got) != 1 || math.Abs(float64(got[0][1])-2/math.Hypot(8191, 2)) > 1e-7 {
		t.Fatalf("weighted normalization %v %v", got, err)
	}
}

func TestRerankerAndWhisper(t *testing.T) {
	for _, kind := range []string{"cohere_azure", "vllm_rerank", "passthrough_reranker"} {
		c := provider(t, Model{Type: kind, RerankPath: "/rerank", Instruction: "relevance"}, func(w http.ResponseWriter, r *http.Request) {
			if (kind == "cohere_azure" && r.URL.Path != "/v2/rerank") || (kind == "vllm_rerank" && r.URL.Path != "/v1/rerank") {
				t.Error(r.URL.Path)
			}
			if body(t, r)["query"] != "relevance\n\nQuery: text" {
				t.Error("bad rerank query")
			}
			_, _ = io.WriteString(w, `{"results":[{"index":1,"score":0.8},{"index":0,"relevance_score":0.2}]}`)
		})
		ranks, err := c.Rerank(t.Context(), role, "text", []string{"a", "b"}, 2)
		want := []Rank{{1, .8}, {0, .2}}
		if kind == "passthrough_reranker" {
			want = []Rank{{0, 1}, {1, 1}}
		}
		if err != nil || !slices.Equal(ranks, want) {
			t.Fatalf("%s: %v %v", kind, ranks, err)
		}
	}
	c := provider(t, Model{Type: "openai_whisper"}, func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		if r.FormValue("model") != "test-model" || r.FormValue("language") != "de" || r.FormValue("timestamp_granularities[]") != "segment" {
			t.Error("missing Whisper fields")
		}
		_, _ = io.WriteString(w, `{"language":"de","segments":[{"text":"Hallo","start":0.0,"end":2,"no_speech_prob":0.02}]}`)
	})
	file := filepath.Join(t.TempDir(), "audio.mp3")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := c.Transcribe(t.Context(), file, "de", "")
	if err != nil || len(got.Segments) != 1 || got.Segments[0].NoSpeechProb != .02 {
		t.Fatalf("bad transcript %v %v", got, err)
	}
}

func TestPricing(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	m := Model{InputRate: 2, OutputRate: 5, CachedRate: ptr(.5), InputUSD: ptr(2), OutputUSD: ptr(5), CachedUSD: ptr(.5), WriteUSD: ptr(3),
		LongContextThresholdTokens: 10, LongContextInputCostMultiplier: 2, LongContextOutputCostMultiplier: 1.5}
	for _, test := range []struct {
		raw  string
		want *float64
	}{
		{`{"prompt_tokens":10,"completion_tokens":2}`, ptr(30e-6)},
		{`{"prompt_tokens":12,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":2,"cache_write_tokens":1}}`, ptr((9*4 + 2*1 + 6 + 2*7.5) / 1e6)},
		{`{"input_tokens":5,"output_tokens":1,"cost":2.47,"cost_currency":"USD"}`, ptr(2.47)},
		{`{"input_tokens":5,"output_tokens":1,"cost":2.47,"cost_currency":"EUR"}`, ptr(15e-6)},
		{`{"input_tokens":3,"output_tokens":4,"input_tokens_details":{"cached_tokens":5}}`, nil},
		{`{"input_tokens":"3","output_tokens":4}`, nil},
		{`{"input_tokens":3}`, nil},
		{`{}`, nil},
	} {
		var p providerUsage
		if err := json.Unmarshal([]byte(test.raw), &p); err != nil {
			t.Fatal(err)
		}
		actual := p.usage(m, "IRIS_CHAT_COURSE_MESSAGE")
		if (test.want == nil) != (actual.TotalCostUSD == nil) || test.want != nil && math.Abs(*test.want-*actual.TotalCostUSD) > 1e-12 {
			t.Errorf("wrong USD total for %s", test.raw)
		}
	}
}
