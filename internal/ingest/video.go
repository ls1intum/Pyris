package ingest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
)

const videoFailed = "TRANSCRIPTION_FAILED"

func (s *Service) processVideo(ctx context.Context, p *runProgress, dto *api.IngestionPipelineExecutionDto) error {
	unit := &dto.PyrisLectureUnit
	source := api.Value(unit.VideoLink)
	cfg := s.cfg.Transcription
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
		return stableFailure(ctx, videoFailed, "Could not read the lecture video URL.", errors.New("video URL must use HTTP or HTTPS"))
	}

	if cfg.TempDir != "" {
		if err := os.MkdirAll(cfg.TempDir, 0700); err != nil {
			return stableFailure(ctx, videoFailed, "Could not prepare media storage.", err)
		}
	}
	dir, err := os.MkdirTemp(cfg.TempDir, "pyris-video-")
	if err != nil {
		return stableFailure(ctx, videoFailed, "Could not prepare media storage.", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "video.mp4")
	p.phase("downloading")
	if api.Value(unit.VideoSourceType) == api.YOUTUBE {
		if err := downloadYouTube(ctx, cfg, source, path); err != nil {
			return err
		}
	} else {
		_, err := timedCommand(ctx, cfg.DownloadTimeoutSeconds, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
			"-protocol_whitelist", "http,https,tcp,tls", "-i", source, "-c", "copy", "-bsf:a", "aac_adtstoasc", "-y", path)
		if err != nil {
			return stableFailure(ctx, videoFailed, "Could not download the lecture video.", err)
		}
	}

	if generate {
		raw, err := s.rawTranscript(ctx, p, path, dir)
		if err != nil {
			return stableFailure(ctx, videoFailed, "Could not transcribe the lecture video.", err)
		}
		unit.Transcription = &raw
		if err := transcriptCheckpoint(ctx, p, unit.LectureUnitId, raw, false); err != nil {
			return err
		}
	}

	segments, err := s.alignVideo(ctx, p, dto.Settings, path, api.Value(unit.Transcription.Segments))
	if err != nil {
		return stableFailure(ctx, videoFailed, "Could not align the transcript to the lecture slides.", err)
	}
	unit.Transcription.Segments = &segments
	return transcriptCheckpoint(ctx, p, unit.LectureUnitId, *unit.Transcription, true)
}

func transcriptCheckpoint(ctx context.Context, p *runProgress, id int, transcript api.TranscriptionDTO, enriched bool) error {
	payload := struct {
		LectureUnitID int `json:"lectureUnitId"`
		api.TranscriptionDTO
	}{LectureUnitID: id, TranscriptionDTO: transcript}
	result, err := json.Marshal(payload)
	if err != nil {
		return stableFailure(ctx, videoFailed, "Could not prepare the transcription checkpoint.", err)
	}
	fields := callback.Fields{"result": string(result)}
	if enriched {
		fields["stageName"], fields["stageProgress"], fields["stageTotal"] = nil, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.callback.Update(fields) {
		// The next update carries the transcript again. Failing here would pay
		// for the whole transcription a second time.
		slog.WarnContext(ctx, "Artemis did not acknowledge the transcript checkpoint", "unit", id)
	}
	return ctx.Err()
}

func (s *Service) rawTranscript(ctx context.Context, p *runProgress, path, dir string) (api.TranscriptionDTO, error) {
	cfg := s.cfg.Transcription
	p.phase("extracting-audio")
	// Encode once directly to the MP3 chunks accepted by Whisper. The previous
	// extract-then-split path encoded the same signal twice.
	_, err := timedCommand(ctx, cfg.ExtractAudioTimeoutSeconds, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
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
	p.stage("transcribing", 0, len(chunks))
	type completed struct {
		duration   float64
		transcript llm.Transcript
	}
	results, err := parallel(ctx, len(chunks), cfg.WhisperMaxWorkers,
		func(ctx context.Context, i int) (completed, error) {
			probed, err := timedCommand(ctx, cfg.ExtractAudioTimeoutSeconds, "ffprobe", "-v", "error",
				"-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", chunks[i])
			if err != nil {
				return completed{}, err
			}
			duration, err := strconv.ParseFloat(strings.TrimSpace(string(probed)), 64)
			if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
				return completed{}, fmt.Errorf("audio chunk %d has an invalid duration", i+1)
			}
			value, err := s.models.Transcribe(ctx, chunks[i], "", "")
			return completed{duration, value}, err
		},
		func(done int) { p.stage("transcribing", done, len(chunks)) },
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
	if normalizedLanguage(winner) == "de" {
		winner = "de"
	} else {
		winner = "en"
	}
	return api.TranscriptionDTO{Language: &winner, Segments: &segments}, nil
}

func timedCommand(ctx context.Context, seconds int, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	return commandOutput(ctx, name, args...)
}

type youTubeMetadata struct {
	IsLive     bool     `json:"is_live"`
	LiveStatus string   `json:"live_status"`
	Duration   *float64 `json:"duration"`
}

func downloadYouTube(ctx context.Context, cfg config.Transcription, source, path string) error {
	output, err := timedCommand(ctx, 30, "yt-dlp", "--dump-json", "--no-warnings", "--no-playlist", "--", source)
	if err != nil {
		return stableFailure(ctx, classifyYouTube(err.Error()), "Could not validate the YouTube video.", err)
	}

	var metadata youTubeMetadata
	if err := json.Unmarshal(output, &metadata); err != nil {
		return stableFailure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not read YouTube video metadata.", err)
	}
	if metadata.IsLive || slices.Contains([]string{"is_live", "is_upcoming", "post_live", "was_live"}, metadata.LiveStatus) {
		return stableFailure(ctx, "YOUTUBE_LIVE", "Livestreams and stream recordings cannot be transcribed.", errors.New("YouTube video has a live status"))
	}
	if metadata.Duration != nil && *metadata.Duration > float64(cfg.YoutubeMaxDurationSeconds) {
		return stableFailure(ctx, "YOUTUBE_TOO_LONG", "The YouTube video exceeds the allowed duration.", errors.New("YouTube video too long"))
	}
	const videoFormat = "bestvideo[height<=1080]+bestaudio/best[height<=1080]/best"
	_, err = timedCommand(ctx, cfg.YoutubeDownloadTimeoutSeconds, "yt-dlp", "-f", videoFormat,
		"--merge-output-format", "mp4", "--no-warnings", "--no-playlist", "-o", path, "--", source)
	if err != nil {
		return stableFailure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not download the YouTube video.", err)
	}
	file, err := os.Stat(path)
	if err != nil {
		return stableFailure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not download the YouTube video.", err)
	}
	if file.Size() == 0 {
		return stableFailure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not download the YouTube video.", errors.New("yt-dlp produced an empty file"))
	}
	return nil
}

var unavailableYouTube = regexp.MustCompile(`video unavailable|removed|age[- ]restricted|not available in your country|sign in`)
var digits = regexp.MustCompile(`\d+`)

func classifyYouTube(message string) string {
	message = strings.ToLower(message)
	switch {
	case strings.Contains(message, "private video"):
		return "YOUTUBE_PRIVATE"
	case unavailableYouTube.MatchString(message):
		return "YOUTUBE_UNAVAILABLE"
	default:
		return "YOUTUBE_DOWNLOAD_FAILED"
	}
}

func (s *Service) alignVideo(ctx context.Context, p *runProgress, settings api.PipelineExecutionSettingsDTO, path string, raw []api.TranscriptionSegmentDTO) ([]api.TranscriptionSegmentDTO, error) {
	out := slices.Clone(raw)
	if out == nil {
		out = []api.TranscriptionSegmentDTO{}
	}
	p.stage("aligning-slides", 0, len(out))
	if len(out) == 0 {
		return out, nil
	}

	labels := make([]int, len(out))
	checked := make([]bool, len(out))
	progress := 0
	probe := func(i int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if checked[i] {
			return nil
		}
		checked[i] = true
		progress++
		defer func() { p.stage("aligning-slides", progress, len(out)) }()
		start, end := out[i].StartTime, out[i].EndTime
		if i+1 < len(out) {
			end = out[i+1].StartTime
		}
		timestamp := max(0, start+0.2*max(0, end-start))
		image, err := timedCommand(ctx, s.cfg.Transcription.ExtractAudioTimeoutSeconds, "ffmpeg", "-nostdin",
			"-hide_banner", "-loglevel", "error", "-ss", strconv.FormatFloat(timestamp, 'f', 6, 64),
			"-i", path, "-frames:v", "1", "-vf", "crop=iw:ih/2:0:ih/2", "-q:v", "2", "-f", "image2pipe", "-vcodec", "mjpeg", "-")
		if err != nil || len(image) == 0 {
			return ctx.Err()
		}
		answer, err := s.think(ctx, p, llm.ChatRequest{
			Role: role(settings, transcriptPipeline, "vision_chat"), PipelineID: billingTranscript, Temperature: api.Ptr(0.0),
			Messages: []llm.Message{
				{"role": "system", "content": videoSlideNumberPrompt},
				imageMessage("", base64.StdEncoding.EncodeToString(image)),
			},
		})
		if err == nil {
			labels[i] = videoSlideNumber(answer)
		}
		return ctx.Err()
	}

	var anchors []int
	for i := 0; i < len(out); i += 50 {
		anchors = append(anchors, i)
	}
	if last := len(out) - 1; anchors[len(anchors)-1] != last {
		anchors = append(anchors, last)
	}
	for _, i := range anchors {
		if err := probe(i); err != nil {
			return nil, err
		}
	}
	var refine func(int, int) error
	refine = func(left, right int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if right-left <= 1 {
			return nil
		}
		if labels[left] > 0 && labels[left] == labels[right] {
			for i := left + 1; i < right; i++ {
				if !checked[i] {
					checked[i] = true
					progress++
				}
				if labels[i] == 0 {
					labels[i] = labels[left]
				}
			}
			p.stage("aligning-slides", progress, len(out))
			return nil
		}
		mid := left + (right-left)/2
		if err := probe(mid); err != nil {
			return err
		}
		if err := refine(left, mid); err != nil {
			return err
		}
		return refine(mid, right)
	}
	for i := 1; i < len(anchors); i++ {
		if err := refine(anchors[i-1], anchors[i]); err != nil {
			return nil, err
		}
	}
	current := -1
	for i := range out {
		if labels[i] != 0 {
			current = labels[i]
		}
		out[i].SlideNumber = api.Ptr(current)
		out[i].Text = strings.TrimSpace(out[i].Text)
	}
	return out, ctx.Err()
}

func videoSlideNumber(text string) int {
	cleaned := strings.ToLower(strings.TrimSpace(text))
	if strings.Contains(cleaned, "null") || strings.Contains(cleaned, "unknown") || strings.HasPrefix(cleaned, "-") {
		return -1
	}
	number, err := strconv.Atoi(digits.FindString(cleaned))
	if err != nil {
		return 0
	}
	if number < 1 {
		return -1
	}
	return number
}

const videoSlideNumberPrompt = "You are an AI that reads slide numbers from images of presentation slides. " +
	"Respond only with the slide number as an integer, or 'null' if no slide number is visible. " +
	"If the image does not look like a presentation slide, respond with 'null'."
