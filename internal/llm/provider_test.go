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
	"testing/synctest"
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
		{"commentary", `{"status":"incomplete","output":[{"type":"message","status":"completed","phase":"commentary","content":[{"type":"output_text","text":"I will look it up."}]}],"usage":{"input_tokens":1,"output_tokens":2}}`, true, false, ErrIncomplete},
		{"half-answer", `{"status":"incomplete","output":[{"type":"message","status":"completed","content":[{"type":"output_text","text":"One. "}]},{"type":"message","status":"incomplete","content":[{"type":"output_text","text":"Tw"}]}],"usage":{"input_tokens":1,"output_tokens":2}}`, true, false, ErrIncomplete},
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

// Only an exhausted output limit is an incomplete answer. Search shows its
// sources without an answer then, but it must report a provider failure.
func TestProviderFailureInsideResponse(t *testing.T) {
	const failed = `{"status":"failed","error":{"code":"server_error","message":"private data"}}`
	for _, tc := range []struct {
		name, reply, reason string
		responses           bool
	}{
		{"response", failed, "(server_error)", true},
		{"response event", "data: {\"type\":\"response.failed\",\"response\":" + failed + "}\n\n", "(server_error)", true},
		{"error event", "data: {\"type\":\"error\",\"code\":\"overloaded\",\"message\":\"private data\"}\n\n", "(overloaded", true},
		{"chunk", "data: {\"error\":{\"message\":\"private data\",\"type\":\"BadRequestError\",\"code\":400}}\n\n", "(400, BadRequestError)", false},
		{"cut response stream", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"private data\"}\n\n", "without a final event", true},
		{"cut chat stream", "data: {\"choices\":[{\"delta\":{\"content\":\"private data\"}}]}\n\n", "without a final event", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := provider(t, Model{Type: "openai_chat", UseResponsesAPI: tc.responses}, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(tc.reply, "{") {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = io.WriteString(w, tc.reply)
			})
			result, err := c.Chat(t.Context(), ChatRequest{Role: role, OnDelta: func(string) {}})
			if err == nil || errors.Is(err, ErrIncomplete) || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private") || result.Message != nil {
				t.Fatalf("wrong failure: %+v %v", result, err)
			}
		})
	}
}

// OpenAI accepts input_text only from the user, the system and the developer.
// A second chat turn failed when an earlier answer was sent that way.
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

// An operator sets sampling values in extra_body for models that must not
// receive the temperature of a pipeline.
func TestExtraBodySampling(t *testing.T) {
	temperature := 0.2
	_, params := chatParams(Model{Type: "openai_chat", ExtraBody: map[string]any{
		"temperature": 0.6, "top_p": 0.95, "chat_template_kwargs": map[string]any{"enable_thinking": true},
	}}, ChatRequest{Temperature: &temperature})
	if params["temperature"] != 0.6 || params["top_p"] != 0.95 || params["chat_template_kwargs"] == nil {
		t.Errorf("sampling values changed: %v", params)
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

func TestRejectionNamesTheField(t *testing.T) {
	c := provider(t, Model{Type: "openai_chat"}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"message":"private prompt","type":"invalid_request_error","param":"input[2].content[0]","code":"invalid value: private"}}`)
	})
	_, err := c.Chat(t.Context(), ChatRequest{Role: role})
	if err == nil || err.Error() != "model provider returned HTTP 400 (invalid_request_error, input[2].content[0])" {
		t.Fatal(err)
	}
}

// Gateways close idle connections and restart. The transport then reports a
// plain EOF, a reset or an unexported HTTP/2 error.
func TestLostConnectionIsRetried(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(http.ResponseWriter)
	}{
		{"before the response", func(http.ResponseWriter) {}},
		{"inside the response", func(w http.ResponseWriter) {
			_, _ = io.WriteString(w, `{"choices":[{"message":`)
			w.(http.Flusher).Flush()
		}},
	} {
		for _, http2 := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, HTTP/2 %t", tc.name, http2), func(t *testing.T) {
				var attempts atomic.Int32
				s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if attempts.Add(1) == 1 {
						tc.drop(w)
						panic(http.ErrAbortHandler)
					}
					_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
				}))
				s.EnableHTTP2 = http2
				s.StartTLS()
				defer s.Close()
				cfg := config.Defaults()
				cfg.Models["m"] = Model{Type: "openai_chat", ID: "m", BaseURL: s.URL}
				cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{role.Pipeline: {"default": {role.Name: {Cloud: "m"}}}}
				result, err := New(&cfg, s.Client()).Chat(t.Context(), ChatRequest{Role: role})
				if err != nil || result.Text != "ok" || attempts.Load() != 2 {
					t.Fatalf("%q after %d attempts: %v", result.Text, attempts.Load(), err)
				}
			})
		}
	}
}

func TestStreamLosesConnection(t *testing.T) {
	const answer = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	for _, tc := range []struct {
		name, first string
		attempts    int32
	}{
		{"after the finish reason", answer, 1},
		{"inside an event", answer[:20], 2},
		{"between two events", answer[:len(answer)/2+1], 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if attempts.Add(1) == 1 {
					_, _ = io.WriteString(w, tc.first)
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				}
				_, _ = io.WriteString(w, answer+"data: [DONE]\n\n")
			}))
			defer s.Close()
			cfg := config.Defaults()
			cfg.Models["m"] = Model{Type: "openai_chat", ID: "m", BaseURL: s.URL}
			cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{role.Pipeline: {"default": {role.Name: {Cloud: "m"}}}}
			result, err := New(&cfg, s.Client()).Chat(t.Context(), ChatRequest{Role: role, OnDelta: func(string) {}, OnReset: func() {}})
			if err != nil || result.Text != "ok" || attempts.Load() != tc.attempts {
				t.Fatalf("%q after %d attempts: %v", result.Text, attempts.Load(), err)
			}
		})
	}
}

func TestTimeoutLimitsSilenceOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var attempts int
		chunks, pause := 8, 9*time.Second
		c := New(new(config.Defaults()), &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			attempts++
			reader, writer := io.Pipe()
			go func() {
				for range chunks {
					select {
					case <-time.After(pause):
					case <-r.Context().Done():
						_ = writer.CloseWithError(r.Context().Err())
						return
					}
					_, _ = io.WriteString(writer, `data: {"choices":[{"delta":{"content":"a"}}]}`+"\n\n")
				}
				_, _ = io.WriteString(writer, `data: {"choices":[{"finish_reason":"stop"}]}`+"\n\n")
				_ = writer.Close()
			}()
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: reader}, nil
		})})
		c.cfg.Models["m"] = Model{Type: "openai_chat", ID: "m", BaseURL: "http://model", RequestTimeoutSeconds: 10}
		c.cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{role.Pipeline: {"default": {role.Name: {Cloud: "m"}}}}
		result, err := c.Chat(t.Context(), ChatRequest{Role: role, OnDelta: func(string) {}})
		if err != nil || result.Text != strings.Repeat("a", chunks) || attempts != 1 {
			t.Fatalf("a slow but steady answer was cut: %q, %v, %d attempts", result.Text, err, attempts)
		}
		attempts, pause = 0, 11*time.Second
		_, err = c.Chat(t.Context(), ChatRequest{Role: role, OnDelta: func(string) {}})
		if !errors.Is(err, context.DeadlineExceeded) || attempts != 2 {
			t.Fatalf("a silent provider needs one retry: %v, %d attempts", err, attempts)
		}
	})
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetryPolicies(t *testing.T) {
	for _, tc := range []struct {
		kind      string
		status    int
		reply     string
		succeedAt int
		attempts  int
		wait      time.Duration
	}{
		{"cohere_azure", 429, "", 3, 3, 0},
		{"cohere_azure", 503, "", 4, 3, 0},
		{"cohere_azure", 401, "", 2, 1, 0},
		{"vllm_rerank", 503, "", 2, 1, 0},
		// The provider asks for a longer pause than a chat would wait.
		{"azure_whisper", 429, "", 4, 4, (30 + 60 + 90) * time.Second},
		{"openai_whisper", 503, "", 3, 3, (10 + 20) * time.Second},
		{"openai_whisper", 200, "<html>", 2, 2, 10 * time.Second},
		{"azure_whisper", 401, "", 2, 1, 0},
	} {
		t.Run(fmt.Sprint(tc.kind, tc.status, tc.reply), func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "audio.mp3")
			if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				var attempts int
				cfg := config.Defaults()
				cfg.Transcription.WhisperModel = "m"
				cfg.Models["m"] = Model{Type: tc.kind, ID: "m", Endpoint: "http://model", BaseURL: "http://model"}
				cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{role.Pipeline: {"default": {role.Name: {Cloud: "m"}}}}
				c := New(&cfg, &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
					attempts++
					status, reply := tc.status, tc.reply
					if attempts >= tc.succeedAt {
						status, reply = 200, `{"results":[{"index":0,"score":1}],"language":"de","text":""}`
					}
					header := http.Header{}
					if strings.HasSuffix(tc.kind, "whisper") {
						header.Set("Retry-After", "300")
					}
					return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(reply))}, nil
				})})
				start := time.Now()
				var err error
				if strings.HasSuffix(tc.kind, "whisper") {
					// The last reply is a silent chunk without a segments field.
					_, err = c.Transcribe(t.Context(), file, "", "")
				} else {
					_, err = c.Rerank(t.Context(), role, "q", []string{"a"}, 1)
				}
				if attempts != tc.attempts || (err == nil) != (tc.succeedAt == tc.attempts) {
					t.Errorf("%d attempts, %v", attempts, err)
				}
				if tc.wait > 0 && time.Since(start) != tc.wait {
					t.Errorf("waited %v, want %v", time.Since(start), tc.wait)
				}
			})
		})
	}
}

func TestReasoningFieldNames(t *testing.T) {
	for _, tc := range []struct{ message, want string }{
		{`{"reasoning_content":"old"}`, "old"},
		{`{"reasoning":"new"}`, "new"},
		{`{"reasoning":{"effort":"low"}}`, ""},
		{`{"reasoning":null}`, ""},
	} {
		var m providerMessage
		if err := json.Unmarshal([]byte(tc.message), &m); err != nil || m.reasoning() != tc.want {
			t.Errorf("%s: %q, %v", tc.message, m.reasoning(), err)
		}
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
