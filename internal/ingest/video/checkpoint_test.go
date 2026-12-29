package video

// This file tests how the transcript is sent to Artemis.

import (
	"context"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
	"github.com/ls1intum/Pyris/internal/ingest/job"
)

// unreachableArtemis is a reporter whose messages do not arrive.
type unreachableArtemis struct{ ingesttest.Reporter }

// Update reports that Artemis did not answer.
func (*unreachableArtemis) Update(callback.Fields) bool { return false }

// TestTranscriptSurvivesUnacknowledgedCheckpoint makes sure that a short
// failure of Artemis does not end the job, because the transcription would have
// to be paid again. A canceled job has to stop.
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
