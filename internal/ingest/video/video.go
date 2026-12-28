package video

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/job"
)

const transcriptionFailed = "TRANSCRIPTION_FAILED"

type Transcriber struct {
	Config *config.Config
	Models job.Models
}

func (t *Transcriber) EnsureTranscript(ctx context.Context, progress *job.Progress, request *api.IngestionPipelineExecutionDto) error {
	unit := &request.PyrisLectureUnit
	source := api.Value(unit.VideoLink)
	settings := t.Config.Transcription
	if !settings.Enabled || source == "" {
		return nil
	}
	needsTranscript := unit.Transcription == nil || unit.Transcription.Segments == nil
	if !needsTranscript {
		if len(*unit.Transcription.Segments) == 0 {
			return nil
		}
		for _, segment := range *unit.Transcription.Segments {
			if api.Value(segment.SlideNumber) != 0 {
				return nil // Already aligned in a previous dispatch.
			}
		}
	}
	sourceURL, err := url.Parse(source)
	if err != nil || sourceURL.Host == "" || (sourceURL.Scheme != "https" && sourceURL.Scheme != "http") {
		return job.Failure(ctx, transcriptionFailed, "Could not read the lecture video URL.", errors.New("video URL must use HTTP or HTTPS"))
	}

	if settings.TempDir != "" {
		if err := os.MkdirAll(settings.TempDir, 0700); err != nil {
			return job.Failure(ctx, transcriptionFailed, "Could not prepare media storage.", err)
		}
	}
	tempDir, err := os.MkdirTemp(settings.TempDir, "pyris-video-")
	if err != nil {
		return job.Failure(ctx, transcriptionFailed, "Could not prepare media storage.", err)
	}
	defer os.RemoveAll(tempDir)
	path := filepath.Join(tempDir, "video.mp4")
	progress.ReportStage("downloading")
	if api.Value(unit.VideoSourceType) == api.YOUTUBE {
		if err := downloadYouTube(ctx, settings, source, path); err != nil {
			return err
		}
	} else {
		_, err := job.RunCommandWithin(ctx, settings.DownloadTimeoutSeconds, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
			"-protocol_whitelist", "http,https,tcp,tls", "-i", source, "-c", "copy", "-bsf:a", "aac_adtstoasc", "-y", path)
		if err != nil {
			return job.Failure(ctx, transcriptionFailed, "Could not download the lecture video.", err)
		}
	}

	if needsTranscript {
		transcribed, err := t.transcribe(ctx, progress, path, tempDir)
		if err != nil {
			return job.Failure(ctx, transcriptionFailed, "Could not transcribe the lecture video.", err)
		}
		unit.Transcription = &transcribed
		if err := sendCheckpoint(ctx, progress, unit.LectureUnitId, transcribed, false); err != nil {
			return err
		}
	}

	segments, err := t.alignToSlides(ctx, progress, request.Settings, path, api.Value(unit.Transcription.Segments))
	if err != nil {
		return job.Failure(ctx, transcriptionFailed, "Could not align the transcript to the lecture slides.", err)
	}
	unit.Transcription.Segments = &segments
	return sendCheckpoint(ctx, progress, unit.LectureUnitId, *unit.Transcription, true)
}

func sendCheckpoint(ctx context.Context, progress *job.Progress, unitID int, transcript api.TranscriptionDTO, isAligned bool) error {
	payload := struct {
		LectureUnitID int `json:"lectureUnitId"`
		api.TranscriptionDTO
	}{LectureUnitID: unitID, TranscriptionDTO: transcript}
	result, err := json.Marshal(payload)
	if err != nil {
		return job.Failure(ctx, transcriptionFailed, "Could not prepare the transcription checkpoint.", err)
	}
	fields := callback.Fields{"result": string(result)}
	if isAligned {
		fields["stageName"], fields["stageProgress"], fields["stageTotal"] = nil, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !progress.Reporter.Update(fields) {
		// The next update carries the transcript again. Failing here would pay
		// for the whole transcription a second time.
		slog.WarnContext(ctx, "Artemis did not acknowledge the transcript checkpoint", "unit", unitID)
	}
	return ctx.Err()
}
