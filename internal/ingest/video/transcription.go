package video

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/language"
	"github.com/ls1intum/Pyris/internal/llm"
)

func (s *Transcriber) rawTranscript(ctx context.Context, p *job.Progress, path, dir string) (api.TranscriptionDTO, error) {
	cfg := s.Config.Transcription
	p.Phase("extracting-audio")
	// Encode once directly to the MP3 chunks accepted by Whisper. The previous
	// extract-then-split path encoded the same signal twice.
	_, err := job.CommandWithin(ctx, cfg.ExtractAudioTimeoutSeconds, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", path, "-map", "0:a:0", "-vn", "-c:a", "libmp3lame", "-b:a", "64k", "-ar", "16000", "-ac", "1",
		"-f", "segment", "-segment_time", strconv.Itoa(cfg.ChunkDurationSeconds), "-reset_timestamps", "1",
		filepath.Join(dir, "part-%08d.mp3"))
	if err != nil {
		return api.TranscriptionDTO{}, err
	}
	chunks, err := filepath.Glob(filepath.Join(dir, "part-*.mp3"))
	if err != nil || len(chunks) == 0 {
		return api.TranscriptionDTO{}, fmt.Errorf("FFmpeg produced no audio chunks: %v", err)
	}
	p.Stage("transcribing", 0, len(chunks))
	type completed struct {
		duration   float64
		transcript llm.Transcript
	}
	results, err := job.Parallel(ctx, len(chunks), cfg.WhisperMaxWorkers,
		func(ctx context.Context, i int) (completed, error) {
			probed, err := job.CommandWithin(ctx, cfg.ExtractAudioTimeoutSeconds, "ffprobe", "-v", "error",
				"-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", chunks[i])
			if err != nil {
				return completed{}, err
			}
			duration, err := strconv.ParseFloat(strings.TrimSpace(string(probed)), 64)
			if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
				return completed{}, fmt.Errorf("audio chunk %d has an invalid duration", i+1)
			}
			value, err := s.Models.Transcribe(ctx, chunks[i], "", "")
			return completed{duration, value}, err
		},
		func(done int) { p.Stage("transcribing", done, len(chunks)) },
	)
	if err != nil {
		return api.TranscriptionDTO{}, err
	}

	segments := make([]api.TranscriptionSegmentDTO, 0)
	votes := make(map[string]int)
	var languages []string
	var start float64
	for _, chunk := range results {
		language := strings.ToLower(strings.TrimSpace(chunk.transcript.Language))
		for _, segment := range chunk.transcript.Segments {
			if segment.NoSpeechProb > cfg.NoSpeechFilterThreshold {
				continue
			}
			segments = append(segments, api.TranscriptionSegmentDTO{
				StartTime: start + segment.Start, EndTime: start + segment.End,
				Text: strings.TrimSpace(segment.Text), SlideNumber: api.Ptr(0),
			})
			if language == "" {
				continue
			}
			if votes[language] == 0 {
				languages = append(languages, language)
			}
			votes[language]++
		}
		start += chunk.duration
	}
	winner, best := "en", 0
	for _, language := range languages {
		if votes[language] > best {
			winner, best = language, votes[language]
		}
	}
	if language.Code(winner) == "de" {
		winner = "de"
	} else {
		winner = "en"
	}
	return api.TranscriptionDTO{Language: &winner, Segments: &segments}, nil
}
