package video

import (
	"context"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
	"github.com/ls1intum/Pyris/internal/ingest/job"
)

type unreachableArtemis struct{ ingesttest.Reporter }

func (*unreachableArtemis) Update(callback.Fields) bool { return false }

func TestTranscriptSurvivesUnacknowledgedCheckpoint(t *testing.T) {
	progress := &job.Progress{Reporter: &unreachableArtemis{}}
	if err := sendCheckpoint(t.Context(), progress, 1, api.TranscriptionDTO{}, false); err != nil {
		t.Errorf("a short Artemis outage discards the transcription: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sendCheckpoint(ctx, progress, 1, api.TranscriptionDTO{}, false); err == nil {
		t.Error("a canceled run continues")
	}
}
