package slides

// This file tests the steps that need no model.

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/ingest/job"
)

// TestRecursiveUnicodeSplits protects the same chunks as in the Python service,
// also for texts in other scripts.
func TestRecursiveUnicodeSplits(t *testing.T) {
	// Reference results from LangChain RecursiveCharacterTextSplitter.
	cases := []struct {
		text string
		want []string
	}{
		{"eine Folie über Datenstrukturen\n\nViele Wörter und Sätze.\nÄpfel 🍎? Natürlich.", []string{
			"eine Folie", "über", "Datenstrukt", "rukturen", "Viele", "Wörter und", "und Sätze.", "Äpfel 🍎?", "Natürlich.",
		}},
		{"  Alfa Beta\nΓάμμα Delta\n\n日本語中文🙂🙂 \r\n Fin.", []string{"Alfa Beta", "Γάμμα Delta", "日本語中文🙂🙂", "Fin."}},
		{strings.Repeat("über🔥", 8), []string{"über🔥über🔥üb", "r🔥über🔥über🔥", "ber🔥über🔥übe", "🔥über🔥über🔥ü", "er🔥über🔥"}},
	}
	for _, tc := range cases {
		if got := splitText(tc.text, 12, 4, slideSeparators); !slices.Equal(got, tc.want) {
			t.Errorf("split %q = %q, want %q", tc.text, got, tc.want)
		}
	}
}

// TestReconcileDisplayNumbers protects the rules for printed numbers: a misread
// number, no number, a deck that starts again, and a gap between numbers that
// do not fit.
func TestReconcileDisplayNumbers(t *testing.T) {
	for _, tc := range []struct{ raw, want []int }{
		{[]int{-1, -1, 1, 2, 6, 4}, []int{-1, -1, 1, 2, 3, 4}},
		{[]int{-1, -1, -1}, []int{1, 2, 3}},
		{[]int{5, -1, 7, 1, -1, 3}, []int{5, 6, 7, 1, 2, 3}},
		{[]int{1, -1, 2}, []int{1, 2, 2}},
	} {
		if got := reconcileDisplayNumbers(tc.raw); !slices.Equal(tc.want, got) {
			t.Errorf("reconcile %v = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// TestAssessPages protects the rating and the text of its flags.
func TestAssessPages(t *testing.T) {
	score, flags := assessPages(map[int][]string{
		3: {strings.Repeat("@", 85)},
		5: {"", " "},
		2: {strings.Repeat("é", 79)},
		1: {strings.Repeat("Lehrinhalt ", 12)},
	})
	if score != 0.25 || !slices.Equal(flags, []string{"empty pages: [5]", "thin pages: [2]", "garbled pages: [3]"}) {
		t.Fatalf("page quality = %v %v", score, flags)
	}
}

// TestErrorsLeaveOutContent makes sure that errors do not contain slide texts
// or the token of a video address, because they are logged.
func TestErrorsLeaveOutContent(t *testing.T) {
	if _, err := parseSlide(`{"display_page_number":"Secret title","academic_description":"x"}`); err == nil || strings.Contains(err.Error(), "Secret") {
		t.Errorf("slide number: %v", err)
	}
	long := strings.Repeat("x", 990)
	_, err := job.RunCommand(t.Context(), "sh", "-c", "echo 'https://video.test/a.m3u8?token=secret"+long+"' >&2; exit 1")
	if err == nil || strings.Contains(err.Error(), "xxx") || !strings.Contains(err.Error(), "https://video.test/a.m3u8?...") {
		t.Errorf("command output: %v", err)
	}
}

// TestSlideResponseFallbacks protects the answers that models give in practice:
// with a Markdown fence, without a number, and with the number as a string.
func TestSlideResponseFallbacks(t *testing.T) {
	for _, tc := range []struct {
		response string
		want     slide
	}{
		{"```json\n{\"display_page_number\":7,\"academic_description\":\"Math\"}\n```", slide{7, "Math"}},
		{`{"academic_description":"Diagram"}`, slide{-1, "Diagram"}},
		{`{"display_page_number":"2","academic_description":"Chart"}`, slide{2, "Chart"}},
	} {
		got, err := parseSlide(tc.response)
		if err != nil || !reflect.DeepEqual(tc.want, got) {
			t.Fatalf("parse slide %q: %#v %v", tc.response, got, err)
		}
	}
	if _, err := parseSlide(`{"display_page_number":1}`); err == nil {
		t.Fatal("accepted vision response without a description")
	}
}
