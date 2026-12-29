//go:build intent_onnx && cgo

package intent

// This file compares the native model with the Python service. It needs the
// files of the model, so it only runs in Docker.

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// parityRow is a query with the result of the Python service.
type parityRow struct {
	Query string  `json:"query"`
	IDs   []int64 `json:"input_ids"`
	Mask  []int64 `json:"attention_mask"`
	Label Intent  `json:"intent"`
	// Logit is nil if only the label is known.
	Logit *float64 `json:"logit"`
}

// TestNativeIntent protects the tokenizer and the decision for texts that are
// easy to get wrong: other scripts, special characters, a zero byte, and a text
// that is too long.
func TestNativeIntent(t *testing.T) {
	m := requireNativeModel(t)
	length128 := make([]int64, maxTokens)
	for i := 1; i < len(length128)-1; i++ {
		length128[i] = []int64{73342, 195625, 1830}[(i-1)%3]
	}
	length128[len(length128)-1] = 2
	rows := []parityRow{
		{Query: "", IDs: []int64{0, 2}, Label: SkipAI},
		{Query: "Lecture 4", IDs: []int64{0, 75625, 6644, 201, 2}, Label: SkipAI},
		{Query: "explain recursion", IDs: []int64{0, 73342, 195625, 1830, 2}, Label: TriggerAI},
		{Query: "was ist ein Deadlock", IDs: []int64{0, 509, 443, 599, 51952, 21135, 2}, Label: TriggerAI},
		{Query: "Hilfe: Größenänderung", IDs: []int64{0, 41316, 12, 66461, 19, 46371, 1619, 2}, Label: SkipAI},
		{Query: "❓Ｃａｆｅ́?", IDs: []int64{0, 6, 245733, 20370, 2242, 32, 2}, Label: SkipAI},
		{Query: "你好，什么是递归？", IDs: []int64{0, 6, 124084, 4, 171815, 139717, 36762, 32, 2}, Label: TriggerAI},
		{Query: "hello\x00world", IDs: []int64{0, 33600, 31, 3, 32554, 2}, Label: SkipAI},
		{Query: "<s>heute <mask> </s>", IDs: []int64{0, 0, 14322, 250001, 2, 2}, Label: SkipAI},
	}
	for _, row := range rows {
		row.Mask = make([]int64, len(row.IDs))
		for i := range row.Mask {
			row.Mask[i] = 1
		}
		t.Run(row.Query, func(t *testing.T) {
			t.Parallel()
			checkNativePrediction(t, m, row)
		})
	}
	lengthQuery := strings.Repeat("explain recursion ", 200)
	ids, mask, err := m.encode(lengthQuery)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, length128) || len(mask) != maxTokens || slices.Contains(mask, 0) {
		t.Fatalf("unexpected truncation (ids=%v mask=%v)", ids, mask)
	}
}

// TestNativeIntentCorpus compares the whole training data with the predictions
// of the Python service. INTENT_PARITY_FIXTURE is the path of the predictions.
func TestNativeIntentCorpus(t *testing.T) {
	path := os.Getenv("INTENT_PARITY_FIXTURE")
	if path == "" {
		t.Skip("set INTENT_PARITY_FIXTURE to compare predictions with Python")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Rows    []parityRow
		Seconds float64
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Rows) == 0 {
		t.Fatal("empty intent parity fixture")
	}
	m := requireNativeModel(t)
	started := time.Now()
	maxError := float64(0)
	worst := ""
	for _, row := range corpus.Rows {
		if row.Logit == nil {
			t.Fatal("reference prediction is missing its numeric score")
		}
		if residual := checkNativePrediction(t, m, row); residual > maxError {
			maxError = residual
			worst = row.Query
		}
	}
	t.Logf("%d queries in %s (Python fixture: %.3fs), maximum logit difference %g", len(corpus.Rows), time.Since(started), corpus.Seconds, maxError)
	if maxError > 5e-5 {
		t.Errorf("logit differs by %g for %q; compare Go and Python ONNX builds on the same platform", maxError, worst)
	}
}

// BenchmarkNativeIntent measures one classification.
func BenchmarkNativeIntent(b *testing.B) {
	m := requireNativeModel(b)
	ctx := context.Background()
	for b.Loop() {
		if _, err := m.classify(ctx, "Was ist der Unterschied zwischen einem Stack und einer Queue?"); err != nil {
			b.Fatal(err)
		}
	}
}

// checkNativePrediction compares the tokens and the label of one query and
// returns the difference of the two results.
func checkNativePrediction(t *testing.T, m *nativeModel, row parityRow) float64 {
	t.Helper()
	ids, mask, err := m.encode(row.Query)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, row.IDs) || !slices.Equal(mask, row.Mask) {
		t.Errorf("query %q encoded ids=%v mask=%v, expected ids=%v mask=%v", row.Query, ids, mask, row.IDs, row.Mask)
	}
	logit, err := m.logit(t.Context(), ids, mask)
	if err != nil {
		t.Fatal(err)
	}
	if label := intentForLogit(logit); label != row.Label {
		t.Errorf("query %q classified %q, expected %q", row.Query, label, row.Label)
	}
	if row.Logit == nil {
		return 0
	}
	if math.IsNaN(logit) {
		t.Errorf("query %q produced NaN logit", row.Query)
	}
	return math.Abs(logit - *row.Logit)
}

// requireNativeModel loads the model, or skips the test if INTENT_MODEL_DIR is
// not set.
func requireNativeModel(t testing.TB) *nativeModel {
	t.Helper()
	dir := os.Getenv("INTENT_MODEL_DIR")
	if dir == "" {
		t.Skip("set INTENT_MODEL_DIR to the real intent model artifacts")
	}
	m, err := openModel(dir, os.Getenv("INTENT_ONNX_LIBRARY"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := m.classify(context.Background(), "warmup"); err != nil {
		t.Fatal(err)
	}
	return m.(*nativeModel)
}
