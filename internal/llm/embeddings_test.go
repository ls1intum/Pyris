package llm

// This file tests the order of vectors and the splitting of long texts.

import (
	"io"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// TestEmbeddingBatches protects two properties: each vector belongs to its
// text, also if the provider changes the order, and a long text gets the
// weighted mean of its parts.
func TestEmbeddingBatches(t *testing.T) {
	client := newTestClient(t, Model{Type: "openai_embedding", RetrievalInstruction: "Q: "}, func(w http.ResponseWriter, r *http.Request) {
		sent := requestBody(t, r)
		if !reflect.DeepEqual(sent["input"], []any{"Q: first", "Q: second"}) {
			t.Error(sent["input"])
		}
		_, _ = io.WriteString(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
	})
	texts := []string{"first", "second"}
	got, err := client.Embed(t.Context(), testRole, texts, true)
	if err != nil || !reflect.DeepEqual(got, [][]float32{{1, 0}, {0, 1}}) || texts[0] != "first" {
		t.Fatalf("raw embedding %v %v", got, err)
	}
	azure := newTestClient(t, Model{Type: "azure_embedding", AzureDeployment: "emb", APIVersion: "v1"}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/openai/deployments/emb/embeddings?api-version=v1" || r.Header.Get("api-key") != "fixture-key" {
			t.Error("wrong embedding route")
		}
		ids := requestBody(t, r)["input"].([]any)
		if len(ids) != 2 || len(ids[0].([]any)) != 8191 || len(ids[1].([]any)) != 2 {
			t.Errorf("unexpected token split: %d chunks", len(ids))
		}
		_, _ = io.WriteString(w, `{"data":[{"embedding":[1,0]},{"embedding":[0,1]}]}`)
	})
	got, err = azure.Embed(t.Context(), testRole, []string{strings.Repeat(" hello", 8193)}, false)
	if err != nil || len(got) != 1 || math.Abs(float64(got[0][1])-2/math.Hypot(8191, 2)) > 1e-7 {
		t.Fatalf("weighted normalization %v %v", got, err)
	}
}
