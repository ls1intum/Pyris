package answer

// This file tests the forms of answers that models have returned.

import (
	"slices"
	"testing"
)

// TestAnswerAttribution protects the connection between a statement and its
// source. Each case is a form that has to be read correctly, or a text that
// must not count as an answer.
func TestAnswerAttribution(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		text string
		used []int
	}{
		{"plain citations, duplicate and out of range", "Matrix[0][1] is a matrix.[3][99][3][1] Other things. [2]", "Matrix[0][1] is a matrix.[3][1] Other things. [2]", []int{2, 0, 1}},
		{"citation on math", "The mean is $$\\mu$$[2] and is defined here.", "The mean is $$\\mu$$[2] and is defined here.", []int{1}},
		{"markdown fences for course code", "Example.[1]\n```go\nvar x = []int{1, 2}\n```", "Example.[1]\n```go\nvar x = []int{1, 2}\n```", []int{0}},
		{"source list as plain text", "An answer.\n\nUsed sources: [2, 1].", "An answer.", []int{0, 1}},
		{"legacy JSON envelope with fences", "```json\n{\"answer\":\"An answer.\",\"used_sources\":[2,1.0,99]}\n```", "An answer.", []int{1}},
		{"JSON with trailing schema leak", `{"answer":"The result.\nUsed_sources: [2]","used_sources":[2,3]}`, "The result.", []int{1, 2}},
		{"JSON report cannot reground rejected citations", `{"answer":"A claim.[99]","used_sources":[1]}`, "", nil},
		{"inline attribution beats reported sources", `{"answer":"A claim.[3][2]","used_sources":[1]}`, "A claim.[3][2]", []int{2, 1}},
		{"embedded legacy JSON with TeX", `BEFORE {"answer":"mean $$\mu$$ of values","used_sources":[1]} AFTER`, "mean $$\\mu$$ of values", []int{0}},
		{"unattributed", "Too little attribution in a fluent answer.", "", nil},
		{"refusal before or after a draft", "This can look like an answer.[1] !none!.", "", nil},
		{"explicit refusal always wins", "!none! This can look like an answer.[1]", "", nil},
		{"refusal in prose", "I can’t answer that.[1]", "", []int{0}},
		{"strip leaked header", "See **Algorithms — Course information** for exercises.[2]", "See **Algorithms** for exercises.[2]", []int{1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, used := Parse(tc.raw, 3)
			if got != tc.text || !slices.Equal(ReadingOrder(got, used), tc.used) {
				t.Fatalf("parse = %q, %v; want %q, %v", got, ReadingOrder(got, used), tc.text, tc.used)
			}
		})
	}
	answer := "matrix[1][2] is indexed. [3][2] Later.[1][3]"
	got := RenumberMarkers(answer, []int{2, 1, 0})
	if got != "matrix[1][2] is indexed. [1][2] Later.[3][1]" {
		t.Fatalf("renumbered answer %q", got)
	}
}
