package transcript

// This file tests grouping, cutting and the comparison with stored rows.

import (
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

// TestTranscriptTimingFromInterleavedSlides makes sure that a chunk has the
// times of its own segments if the lecturer comes back to a slide. The citation
// in the chat opens the video at this time.
func TestTranscriptTimingFromInterleavedSlides(t *testing.T) {
	input := []api.TranscriptionSegmentDTO{
		{SlideNumber: api.Ptr(4), StartTime: 0, EndTime: 6, Text: strings.Repeat("Ä", 625) + ". "},
		{SlideNumber: api.Ptr(5), StartTime: 7, EndTime: 8, Text: "This is another slide."},
		{SlideNumber: api.Ptr(4), StartTime: 10, EndTime: 12, Text: strings.Repeat("界", 625)},
	}
	groups := GroupBySlide(&api.TranscriptionDTO{Segments: &input})
	preparer := &Preparer{}
	chunks, err := preparer.splitByTopic(t.Context(), llm.Role{}, groups[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || chunks[0].StartTime != 0 || chunks[0].EndTime != 6 ||
		chunks[1].StartTime != 10 || chunks[1].EndTime != 12 {
		t.Fatalf("semantic chunk timestamps ignored source slide groups: %v", chunks)
	}
}

// TestTranscriptRequiresAllContentWithinPage makes sure that a transcript is
// written again if a chunk is missing or if the rows come from different runs.
func TestTranscriptRequiresAllContentWithinPage(t *testing.T) {
	stamp := "content-1"
	source := []api.TranscriptionSegmentDTO{
		{SlideNumber: api.Ptr(1), StartTime: 0, EndTime: 2, Text: "One part"},
		{SlideNumber: api.Ptr(1), StartTime: 3, EndTime: 4, Text: "Second part"},
	}
	groups := GroupBySlide(&api.TranscriptionDTO{Segments: &source})
	rows := []vector.Hit{
		{Properties: map[string]any{"ingestion_run_id": "run", "page_number": 1, "content_fingerprint": stamp,
			"segment_start_time": 0.0, "segment_end_time": 2.0, "segment_text": "One part"}},
		{Properties: map[string]any{"ingestion_run_id": "run", "page_number": 1, "content_fingerprint": stamp,
			"segment_start_time": 3.0, "segment_end_time": 4.0, "segment_text": "Second part"}},
	}
	if !IsComplete(rows, groups, &stamp) || IsComplete(rows[:1], groups, &stamp) {
		t.Fatal("only a complete transcript may be reused")
	}
	rows[0].Properties["ingestion_run_id"] = "different run"
	if IsComplete(rows, groups, &stamp) {
		t.Fatal("mixed transcript generations cannot be reused")
	}
}

// TestStampedTranscriptIgnoresInexactTimes makes sure that rows of the Python
// service are kept, although it stored the times of the whole slide for some
// chunks. Without a fingerprint, the times have to fit.
func TestStampedTranscriptIgnoresInexactTimes(t *testing.T) {
	groups := GroupBySlide(&api.TranscriptionDTO{Segments: &[]api.TranscriptionSegmentDTO{
		{StartTime: 1, EndTime: 4, Text: "First part.", SlideNumber: api.Ptr(1)},
		{StartTime: 4, EndTime: 9, Text: "Second part.", SlideNumber: api.Ptr(1)},
	}})
	rows := func(stamp any, texts ...string) []vector.Hit {
		var hits []vector.Hit
		for _, text := range texts {
			hits = append(hits, vector.Hit{Properties: map[string]any{
				"page_number": 1, "segment_text": text, "segment_start_time": 0.0, "segment_end_time": 7.0, "content_fingerprint": stamp,
			}})
		}
		return hits
	}
	stamp := api.Ptr("v1")
	if !IsComplete(rows("v1", "Second part.", "First part."), groups, stamp) {
		t.Error("a transcript from the Python service is processed again")
	}
	if IsComplete(rows("v1", "First part."), groups, stamp) {
		t.Error("an incomplete transcript is accepted")
	}
	if IsComplete(rows(nil, "First part. Second part."), groups, stamp) {
		t.Error("unstamped rows with other times are accepted")
	}
}
