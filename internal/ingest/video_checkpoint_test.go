package ingest

import (
	"context"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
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
