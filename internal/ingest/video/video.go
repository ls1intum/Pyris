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

const videoFailed = "TRANSCRIPTION_FAILED"

type Transcriber struct {
	Config *config.Config
	Models job.Models
}

func (s *Transcriber) Process(ctx context.Context, p *job.Progress, dto *api.IngestionPipelineExecutionDto) error {
	unit := &dto.PyrisLectureUnit
	source := api.Value(unit.VideoLink)
	cfg := s.Config.Transcription
	if !cfg.Enabled || source == "" {
		return nil
	}
	generate := unit.Transcription == nil || unit.Transcription.Segments == nil
	if !generate {
		if len(*unit.Transcription.Segments) == 0 {
			return nil
		}
		for _, segment := range *unit.Transcription.Segments {
			if api.Value(segment.SlideNumber) != 0 {
				return nil // Already aligned in a previous dispatch.
			}
		}
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return job.Failure(ctx, videoFailed, "Could not read the lecture video URL.", errors.New("video URL must use HTTP or HTTPS"))
	}

	if cfg.TempDir != "" {
		if err := os.MkdirAll(cfg.TempDir, 0700); err != nil {
			return job.Failure(ctx, videoFailed, "Could not prepare media storage.", err)
		}
	}
	dir, err := os.MkdirTemp(cfg.TempDir, "pyris-video-")
	if err != nil {
		return job.Failure(ctx, videoFailed, "Could not prepare media storage.", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "video.mp4")
	p.Phase("downloading")
	if api.Value(unit.VideoSourceType) == api.YOUTUBE {
		if err := downloadYouTube(ctx, cfg, source, path); err != nil {
			return err
		}
	} else {
		_, err := job.CommandWithin(ctx, cfg.DownloadTimeoutSeconds, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
			"-protocol_whitelist", "http,https,tcp,tls", "-i", source, "-c", "copy", "-bsf:a", "aac_adtstoasc", "-y", path)
		if err != nil {
			return job.Failure(ctx, videoFailed, "Could not download the lecture video.", err)
		}
	}

	if generate {
		raw, err := s.rawTranscript(ctx, p, path, dir)
		if err != nil {
			return job.Failure(ctx, videoFailed, "Could not transcribe the lecture video.", err)
		}
		unit.Transcription = &raw
		if err := transcriptCheckpoint(ctx, p, unit.LectureUnitId, raw, false); err != nil {
			return err
		}
	}

	segments, err := s.alignVideo(ctx, p, dto.Settings, path, api.Value(unit.Transcription.Segments))
	if err != nil {
		return job.Failure(ctx, videoFailed, "Could not align the transcript to the lecture slides.", err)
	}
	unit.Transcription.Segments = &segments
	return transcriptCheckpoint(ctx, p, unit.LectureUnitId, *unit.Transcription, true)
}

func transcriptCheckpoint(ctx context.Context, p *job.Progress, id int, transcript api.TranscriptionDTO, enriched bool) error {
	payload := struct {
		LectureUnitID int `json:"lectureUnitId"`
		api.TranscriptionDTO
	}{LectureUnitID: id, TranscriptionDTO: transcript}
	result, err := json.Marshal(payload)
	if err != nil {
		return job.Failure(ctx, videoFailed, "Could not prepare the transcription checkpoint.", err)
	}
	fields := callback.Fields{"result": string(result)}
	if enriched {
		fields["stageName"], fields["stageProgress"], fields["stageTotal"] = nil, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.Callback.Update(fields) {
		// The next update carries the transcript again. Failing here would pay
		// for the whole transcription a second time.
		slog.WarnContext(ctx, "Artemis did not acknowledge the transcript checkpoint", "unit", id)
	}
	return ctx.Err()
}
