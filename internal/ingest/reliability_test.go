package ingest

import (
	"context"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/vector"
)

type unreachableArtemis struct{ recordedProgress }

func (*unreachableArtemis) Update(callback.Fields) bool { return false }

func TestTranscriptSurvivesUnacknowledgedCheckpoint(t *testing.T) {
	p := &runProgress{callback: &unreachableArtemis{}}
	if err := transcriptCheckpoint(t.Context(), p, 1, api.TranscriptionDTO{}, false); err != nil {
		t.Errorf("a short Artemis outage discards the transcription: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := transcriptCheckpoint(ctx, p, 1, api.TranscriptionDTO{}, false); err == nil {
		t.Error("a canceled run continues")
	}
}

// The Python service stored the time range of the whole slide for some chunks.
func TestStampedTranscriptIgnoresInexactTimes(t *testing.T) {
	groups := transcriptGroups(&api.TranscriptionDTO{Segments: &[]api.TranscriptionSegmentDTO{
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
	if !completeTranscript(rows("v1", "Second part.", "First part."), groups, stamp) {
		t.Error("a transcript from the Python service is processed again")
	}
	if completeTranscript(rows("v1", "First part."), groups, stamp) {
		t.Error("an incomplete transcript is accepted")
	}
	if completeTranscript(rows(nil, "First part. Second part."), groups, stamp) {
		t.Error("unstamped rows with other times are accepted")
	}
}

func TestVideoFrameHasNoEmptyText(t *testing.T) {
	message := imageMessage("", "YWJj")
	content := message["content"].([]any)
	image := content[0].(map[string]any)["image_url"].(map[string]any)
	if len(content) != 1 || image["detail"] != "high" {
		t.Errorf("unexpected frame message %v", message)
	}
	if len(imageMessage("Lecture", "YWJj")["content"].([]any)) != 2 {
		t.Error("the slide context is missing")
	}
}
