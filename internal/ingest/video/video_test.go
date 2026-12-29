package video

// This file tests the steps with a generated video, and yt-dlp with a script in
// its place.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/llm"
)

// TestVideoDownloadTranscribeAndResume protects the whole path: the pieces of
// the sound and their times, the two messages to Artemis, the stages, and the
// removal of the files. A second job with the first transcript must not ask
// Whisper again.
func TestVideoDownloadTranscribeAndResume(t *testing.T) {
	ingesttest.RequireCommand(t, "ffmpeg")
	ingesttest.RequireCommand(t, "ffprobe")
	video := filepath.Join(t.TempDir(), "synthetic.mp4")
	_, err := job.RunCommandWithin(t.Context(), 15, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=5", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=16000",
		"-t", "3.5", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-y", video)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, video)
	}))
	t.Cleanup(server.Close)

	cfg := config.Defaults()
	cfg.Transcription.Enabled = true
	cfg.Transcription.TempDir = t.TempDir()
	cfg.Transcription.ChunkDurationSeconds = 2
	cfg.Transcription.DownloadTimeoutSeconds = 15
	cfg.Transcription.ExtractAudioTimeoutSeconds = 15
	models := &ingesttest.Models{
		OnTranscribe: func(_ context.Context, path string) (llm.Transcript, error) {
			file, err := os.Stat(path)
			if err != nil || file.Size() == 0 {
				return llm.Transcript{}, fmt.Errorf("Whisper chunk is unreadable: %v", err)
			}
			return llm.Transcript{Language: "german", Segments: []llm.Segment{
				{Start: 0.1, End: 0.8, Text: "  Ein Test. "},
				{Start: 0.8, End: 1.0, Text: "rejected noise", NoSpeechProb: 0.95},
			}}, nil
		},
	}
	transcriber := &Transcriber{Config: &cfg, Models: models}
	request := api.IngestionPipelineExecutionDto{PyrisLectureUnit: api.LectureUnitPageDTO{
		LectureUnitId: 31, VideoLink: api.Ptr(server.URL),
	}}
	reporter := &ingesttest.Reporter{}
	if err := transcriber.EnsureTranscript(t.Context(), &job.Progress{Reporter: reporter}, &request); err != nil {
		t.Fatalf("process video: %v (%v)", err, errors.Unwrap(err))
	}
	if len(reporter.Updates) != 2 || models.TranscribeCalls.Load() != 2 {
		t.Fatalf("expected two acknowledged checkpoints and two audio chunks, got %v and %d", reporter.Updates, models.TranscribeCalls.Load())
	}
	var raw, aligned struct {
		LectureUnitID int `json:"lectureUnitId"`
		api.TranscriptionDTO
	}
	if err := decodeCheckpoint(reporter.Updates[0]["result"], &raw); err != nil {
		t.Fatal(err)
	}
	if err := decodeCheckpoint(reporter.Updates[1]["result"], &aligned); err != nil {
		t.Fatal(err)
	}
	if raw.LectureUnitID != 31 || api.Value(raw.Language) != "de" || len(api.Value(raw.Segments)) != 2 {
		t.Fatalf("raw checkpoint fields = %#v", raw)
	}
	for i, segment := range api.Value(raw.Segments) {
		if api.Value(segment.SlideNumber) != 0 || segment.Text != "Ein Test." || (i == 1 && segment.StartTime <= 2) {
			t.Fatalf("raw segment %d has wrong text, slide, or offset: %#v", i, segment)
		}
	}
	for _, segment := range api.Value(aligned.Segments) {
		if api.Value(segment.SlideNumber) != 1 {
			t.Fatalf("aligned transcript did not identify a slide: %#v", segment)
		}
	}
	if reporter.Updates[1]["stageName"] != nil {
		t.Fatal("enriched checkpoint did not clear the transcription stage")
	}
	stages := make([]string, 0)
	for _, frame := range reporter.Frames {
		name, _ := frame["stageName"].(string)
		if len(stages) == 0 || stages[len(stages)-1] != name {
			stages = append(stages, name)
		}
	}
	if !slices.Equal(stages, []string{"downloading", "extracting-audio", "transcribing", "aligning-slides"}) {
		t.Fatalf("transcription stages = %v", stages)
	}
	attempts := models.TranscribeCalls.Load()
	request.PyrisLectureUnit.Transcription = &raw.TranscriptionDTO
	reporter = &ingesttest.Reporter{}
	if err := transcriber.EnsureTranscript(t.Context(), &job.Progress{Reporter: reporter}, &request); err != nil {
		t.Fatal(err)
	}
	if len(reporter.Updates) != 1 || models.TranscribeCalls.Load() != attempts {
		t.Fatal("resuming a raw transcript reran Whisper or wrote the raw checkpoint")
	}

	files, err := os.ReadDir(cfg.Transcription.TempDir)
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary media not cleaned up: %v %v", files, err)
	}
}

// TestYouTubeMetadataAndCancellation protects the messages and codes for videos
// that cannot be used, and that yt-dlp stops when the job is canceled.
func TestYouTubeMetadataAndCancellation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "yt-dlp")
	script := `#!/bin/sh
case "$*" in
  *private*) echo 'ERROR: Private video. Sign in if you have access.' >&2; exit 1 ;;
  *removed*) echo 'ERROR: Video unavailable. This video has been removed.' >&2; exit 1 ;;
  *live*) printf '%s\n' '{"live_status":"was_live","duration":25}' ;;
  *duration*) printf '%s\n' '{"live_status":"not_live","duration":21500}' ;;
  *slow*) sleep 90 ;;
  *success*)
    if [ "$1" = "--dump-json" ]; then
      printf '%s\n' '{"live_status":"not_live","duration":10}'
    else
      while [ "$1" != "-o" ]; do shift; done
      printf 'media' > "$2"
    fi ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := config.Transcription{YoutubeMaxDurationSeconds: 100, YoutubeDownloadTimeoutSeconds: 3}
	for _, tc := range []struct{ url, message string }{
		{"private", "Could not validate the YouTube video."},
		{"removed", "Could not validate the YouTube video."},
		{"live", "Livestreams and stream recordings cannot be transcribed."},
		{"duration", "The YouTube video exceeds the allowed duration."},
	} {
		err := downloadYouTube(t.Context(), cfg, "https://youtube.invalid/"+tc.url, filepath.Join(dir, tc.url+".mp4"))
		if err == nil || err.Error() != tc.message {
			t.Errorf("%s returned %v", tc.url, err)
		}
	}
	for message, want := range map[string]string{
		"Private video. Sign in if you have access.": "YOUTUBE_PRIVATE",
		"Age restricted. Sign in":                    "YOUTUBE_UNAVAILABLE",
		"Connection interrupted":                     "YOUTUBE_DOWNLOAD_FAILED",
	} {
		if got := youTubeFailureCode(message); got != want {
			t.Errorf("classify %q = %s, want %s", message, got, want)
		}
	}
	if err := downloadYouTube(t.Context(), cfg, "https://youtube.invalid/success", filepath.Join(dir, "success.mp4")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := downloadYouTube(ctx, cfg, "https://youtube.invalid/slow", filepath.Join(dir, "slow.mp4")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelling yt-dlp RPC = %v", err)
	}
}

// decodeCheckpoint reads the transcript from a callback, where it is a string
// with JSON.
func decodeCheckpoint(value any, out any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("checkpoint result is not a JSON string")
	}
	return json.Unmarshal([]byte(text), out)
}
