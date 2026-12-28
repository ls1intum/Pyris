package video

// This file turns the sound of a video into text.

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

// transcribe returns the transcript of the video at path. All slide numbers are
// 0, which means that they are not known yet. tempDir takes the pieces of the
// sound.
//
// Pieces without speech are left out. The language is "de" if German has the
// most segments, otherwise "en".
func (t *Transcriber) transcribe(ctx context.Context, progress *job.Progress, path, tempDir string) (api.TranscriptionDTO, error) {
	settings := t.Config.Transcription
	progress.ReportStage("extracting-audio")
	// Whisper accepts only files of a limited size. FFmpeg writes the pieces
	// directly, so the sound is compressed only once.
	_, err := job.RunCommandWithin(ctx, settings.ExtractAudioTimeoutSeconds, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", path, "-map", "0:a:0", "-vn", "-c:a", "libmp3lame", "-b:a", "64k", "-ar", "16000", "-ac", "1",
		"-f", "segment", "-segment_time", strconv.Itoa(settings.ChunkDurationSeconds), "-reset_timestamps", "1",
		filepath.Join(tempDir, "part-%08d.mp3"))
	if err != nil {
		return api.TranscriptionDTO{}, err
	}
	chunks, err := filepath.Glob(filepath.Join(tempDir, "part-*.mp3"))
	if err != nil || len(chunks) == 0 {
		return api.TranscriptionDTO{}, fmt.Errorf("FFmpeg produced no audio chunks: %v", err)
	}
	progress.ReportStageProgress("transcribing", 0, len(chunks))
	type transcribedChunk struct {
		duration   float64
		transcript llm.Transcript
	}
	results, err := job.Parallel(ctx, len(chunks), settings.WhisperMaxWorkers,
		func(ctx context.Context, i int) (transcribedChunk, error) {
			// A piece can be a little longer or shorter than requested. The
			// times of the next pieces depend on the real length.
			output, err := job.RunCommandWithin(ctx, settings.ExtractAudioTimeoutSeconds, "ffprobe", "-v", "error",
				"-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", chunks[i])
			if err != nil {
				return transcribedChunk{}, err
			}
			duration, err := strconv.ParseFloat(strings.TrimSpace(string(output)), 64)
			if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
				return transcribedChunk{}, fmt.Errorf("audio chunk %d has an invalid duration", i+1)
			}
			transcript, err := t.Models.Transcribe(ctx, chunks[i], "", "")
			return transcribedChunk{duration, transcript}, err
		},
		func(done int) { progress.ReportStageProgress("transcribing", done, len(chunks)) },
	)
	if err != nil {
		return api.TranscriptionDTO{}, err
	}

	segments := make([]api.TranscriptionSegmentDTO, 0)
	votes := make(map[string]int)
	var languages []string
	var chunkStart float64
	for _, chunk := range results {
		detectedLanguage := strings.ToLower(strings.TrimSpace(chunk.transcript.Language))
		for _, segment := range chunk.transcript.Segments {
			if segment.NoSpeechProb > settings.NoSpeechFilterThreshold {
				continue
			}
			segments = append(segments, api.TranscriptionSegmentDTO{
				StartTime: chunkStart + segment.Start, EndTime: chunkStart + segment.End,
				Text: strings.TrimSpace(segment.Text), SlideNumber: api.Ptr(0),
			})
			if detectedLanguage == "" {
				continue
			}
			if votes[detectedLanguage] == 0 {
				languages = append(languages, detectedLanguage)
			}
			votes[detectedLanguage]++
		}
		chunkStart += chunk.duration
	}
	mostFrequent, mostVotes := "en", 0
	for _, detectedLanguage := range languages {
		if votes[detectedLanguage] > mostVotes {
			mostFrequent, mostVotes = detectedLanguage, votes[detectedLanguage]
		}
	}
	if language.ParseCode(mostFrequent) == "de" {
		mostFrequent = "de"
	} else {
		mostFrequent = "en"
	}
	return api.TranscriptionDTO{Language: &mostFrequent, Segments: &segments}, nil
}
