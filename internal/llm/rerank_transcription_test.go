package llm

// This file tests rerankers and audio transcription.

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestRerankerAndWhisper protects the requests to the three kinds of rerankers
// and to Whisper, and that both names of the score are understood.
func TestRerankerAndWhisper(t *testing.T) {
	for _, kind := range []string{"cohere_azure", "vllm_rerank", "passthrough_reranker"} {
		client := newTestClient(t, Model{Type: kind, RerankPath: "/rerank", Instruction: "relevance"}, func(w http.ResponseWriter, r *http.Request) {
			if (kind == "cohere_azure" && r.URL.Path != "/v2/rerank") || (kind == "vllm_rerank" && r.URL.Path != "/v1/rerank") {
				t.Error(r.URL.Path)
			}
			if requestBody(t, r)["query"] != "relevance\n\nQuery: text" {
				t.Error("bad rerank query")
			}
			_, _ = io.WriteString(w, `{"results":[{"index":1,"score":0.8},{"index":0,"relevance_score":0.2}]}`)
		})
		ranks, err := client.Rerank(t.Context(), testRole, "text", []string{"a", "b"}, 2)
		want := []RankedDocument{{1, .8}, {0, .2}}
		if kind == "passthrough_reranker" {
			want = []RankedDocument{{0, 1}, {1, 1}}
		}
		if err != nil || !slices.Equal(ranks, want) {
			t.Fatalf("%s: %v %v", kind, ranks, err)
		}
	}
	client := newTestClient(t, Model{Type: "openai_whisper"}, func(w http.ResponseWriter, r *http.Request) {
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
	got, err := client.Transcribe(t.Context(), file, "de", "")
	if err != nil || len(got.Segments) != 1 || got.Segments[0].NoSpeechProb != .02 {
		t.Fatalf("bad transcript %v %v", got, err)
	}
}
