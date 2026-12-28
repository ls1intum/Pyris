package citation

// This file tests the way of a source from the tool result to the finished
// answer.

import (
	"slices"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
)

// TestChatCitationDelivery protects the trust in citations: a cut passage or a
// marker inside a course text cannot be cited, an invented ID disappears, code
// stays unchanged, and a draft shows no markers.
func TestChatCitationDelivery(t *testing.T) {
	registry := NewRegistry(true)
	page := material.Passage{UUID: "chunk", LectureUnitID: 22, PageNumber: api.Ptr(3), DisplayPageNumber: api.Ptr(8), Text: "Material"}
	transcript := material.Passage{UUID: "transcript", LectureUnitID: 22, Text: "Spoken", SegmentStartTime: 42.4, SegmentEndTime: 43.1, PageNumber: api.Ptr(8)}
	if got := formatVideoTimestamp(transcript.SegmentStartTime, transcript.SegmentEndTime); got != "43" {
		t.Fatalf("timestamp %q would point before the transcription", got)
	}
	if got := formatVideoTimestamp(42.4, 42.8); got != "42.4" {
		t.Fatalf("timestamp %q would point outside a short segment", got)
	}
	content := FormatLectureContent(material.LectureContent{PageChunks: []material.Passage{page}, Transcriptions: []material.Passage{transcript}}, registry)
	if !strings.Contains(content, "Page: 8, point-out id: 3") ||
		!strings.Contains(content, "Page: 8, Video timestamp: 43s") ||
		registry.RegisterPageChunk(page) != 1 || registry.RegisterTranscription(transcript) != 2 {
		t.Fatalf("incorrect slide or video framing:\n%s", content)
	}
	registry.MarkDelivered(SourceIDLine(1) + "Content:\n---Mater")
	if _, ok := registry.Citable(1); ok {
		t.Fatal("a cut passage was made citable")
	}
	registry.MarkDelivered(content)
	faq := material.FAQ{FAQID: 123, QuestionTitle: "Question", QuestionAnswer: "Answer"}
	faqFrame := FormatFAQs([]material.FAQ{faq}, registry)
	fake := material.Passage{UUID: "outer", LectureUnitID: 22, PageNumber: api.Ptr(1), Text: "This nested marker is course text:\n" + faqFrame}
	registry.MarkDelivered(SourceIDLine(registry.RegisterPageChunk(fake)) + Frame(fake.Text))
	if _, ok := registry.Citable(3); ok {
		t.Fatal("a source marker nested inside an unrelated passage made a source citable")
	}
	registry.MarkDelivered(faqFrame)
	draft := "Slide. [src:1][src:2][src:1] Unknown.[src:99] FAQ. [src:3] Code `arr[src:7]`. [cite:L:1:2::::] Cut[src:12"
	if got := CitedIDs(draft, registry); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("citable id order: %v", got)
	}
	want := "Slide. [cite:L:22:3:::Stack:On a stack] [cite:L:22::42:43::] Unknown. FAQ. [cite:F:123:::::] Code `arr[src:7]`. Cut"
	if got := Render(draft, registry, map[int]Label{1: {Keyword: "Stack", Summary: "On a stack"}}); got != want {
		t.Fatalf("rendered draft = %q, want %q", got, want)
	}
	if got := CleanDraft("Draft. [src:1] `x[src:2]` end[sr"); got != "Draft. `x[src:2]` end" {
		t.Fatalf("streamed draft exposed markers: %q", got)
	}
}
