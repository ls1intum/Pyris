package llm

// This file tests failures: refused requests, lost connections, silence, and
// how often each is repeated.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
)

// TestProviderFailureInsideResponse protects the difference between an answer
// that is too long and a failed provider. The global search shows its sources
// without an answer in the first case, and reports an error in the second.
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
			client := newTestClient(t, Model{Type: "openai_chat", UseResponsesAPI: tc.responses}, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(tc.reply, "{") {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = io.WriteString(w, tc.reply)
			})
			result, err := client.Chat(t.Context(), ChatRequest{Role: testRole, OnDelta: func(string) {}})
			if err == nil || errors.Is(err, ErrIncomplete) || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private") || result.Message != nil {
				t.Fatalf("wrong failure: %+v %v", result, err)
			}
		})
	}
}

// TestProviderErrorHandling protects that a refusal is not repeated, that a
// long pause ends the request, that a canceled run stops at once, and that the
// reply does not appear in the error.
func TestProviderErrorHandling(t *testing.T) {
	for _, status := range []int{400, 401, 403, 429, 500} {
		var attempts atomic.Int32
		client := newTestClient(t, Model{Type: "openai_chat"}, func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.Header().Set("Retry-After", "35")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "private data")
		})
		_, err := client.Chat(t.Context(), ChatRequest{Role: testRole})
		if err == nil || strings.Contains(err.Error(), "private") || attempts.Load() != 1 {
			t.Errorf("unexpected retry policy for %d", status)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	client := newTestClient(t, Model{Type: "openai_chat"}, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	_, err := client.Chat(ctx, ChatRequest{Role: testRole, OnReset: cancel})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	if delay := retryAfter(http.Header{"Retry-After-Ms": {"250"}, "Retry-After": {"10"}}); delay != 250*time.Millisecond {
		t.Fatal(delay)
	}
}

// TestRejectionNamesTheField makes sure that an operator sees which field the
// provider refused, but not the prompt.
func TestRejectionNamesTheField(t *testing.T) {
	client := newTestClient(t, Model{Type: "openai_chat"}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"message":"private prompt","type":"invalid_request_error","param":"input[2].content[0]","code":"invalid value: private"}}`)
	})
	_, err := client.Chat(t.Context(), ChatRequest{Role: testRole})
	if err == nil || err.Error() != "model provider returned HTTP 400 (invalid_request_error, input[2].content[0])" {
		t.Fatal(err)
	}
}

// TestLostConnectionIsRetried protects chats against servers that close idle
// connections or restart. Go reports this as a plain EOF, a reset or an
// unexported HTTP/2 error.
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
				server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if attempts.Add(1) == 1 {
						tc.drop(w)
						panic(http.ErrAbortHandler)
					}
					_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
				}))
				server.EnableHTTP2 = http2
				server.StartTLS()
				defer server.Close()
				cfg := config.Defaults()
				cfg.Models["m"] = Model{Type: "openai_chat", ID: "m", BaseURL: server.URL}
				cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{testRole.Pipeline: {"default": {testRole.Name: {Cloud: "m"}}}}
				result, err := New(&cfg, server.Client()).Chat(t.Context(), ChatRequest{Role: testRole})
				if err != nil || result.Text != "ok" || attempts.Load() != 2 {
					t.Fatalf("%q after %d attempts: %v", result.Text, attempts.Load(), err)
				}
			})
		}
	}
}

// TestStreamLosesConnection protects a streamed answer. It is complete after
// its finish reason, even if the connection breaks. Before that, the request is
// repeated.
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
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if attempts.Add(1) == 1 {
					_, _ = io.WriteString(w, tc.first)
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				}
				_, _ = io.WriteString(w, answer+"data: [DONE]\n\n")
			}))
			defer server.Close()
			cfg := config.Defaults()
			cfg.Models["m"] = Model{Type: "openai_chat", ID: "m", BaseURL: server.URL}
			cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{testRole.Pipeline: {"default": {testRole.Name: {Cloud: "m"}}}}
			result, err := New(&cfg, server.Client()).Chat(t.Context(), ChatRequest{Role: testRole, OnDelta: func(string) {}, OnReset: func() {}})
			if err != nil || result.Text != "ok" || attempts.Load() != tc.attempts {
				t.Fatalf("%q after %d attempts: %v", result.Text, attempts.Load(), err)
			}
		})
	}
}

// TestTimeoutLimitsSilenceOnly makes sure that a slow answer is not cut while
// it still arrives, and that a silent provider is asked once more.
func TestTimeoutLimitsSilenceOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var attempts int
		chunks, pause := 8, 9*time.Second
		client := New(new(config.Defaults()), &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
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
		client.cfg.Models["m"] = Model{Type: "openai_chat", ID: "m", BaseURL: "http://model", RequestTimeoutSeconds: 10}
		client.cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{testRole.Pipeline: {"default": {testRole.Name: {Cloud: "m"}}}}
		result, err := client.Chat(t.Context(), ChatRequest{Role: testRole, OnDelta: func(string) {}})
		if err != nil || result.Text != strings.Repeat("a", chunks) || attempts != 1 {
			t.Fatalf("a slow but steady answer was cut: %q, %v, %d attempts", result.Text, err, attempts)
		}
		attempts, pause = 0, 11*time.Second
		_, err = client.Chat(t.Context(), ChatRequest{Role: testRole, OnDelta: func(string) {}})
		if !errors.Is(err, context.DeadlineExceeded) || attempts != 2 {
			t.Fatalf("a silent provider needs one retry: %v, %d attempts", err, attempts)
		}
	})
}

// TestRetryPolicies protects the different rules for rerankers and Whisper,
// including the length of the pauses.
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
				cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{testRole.Pipeline: {"default": {testRole.Name: {Cloud: "m"}}}}
				client := New(&cfg, &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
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
					_, err = client.Transcribe(t.Context(), file, "", "")
				} else {
					_, err = client.Rerank(t.Context(), testRole, "q", []string{"a"}, 1)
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
