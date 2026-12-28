package video

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/job"
)

type videoMetadata struct {
	IsLive     bool     `json:"is_live"`
	LiveStatus string   `json:"live_status"`
	Duration   *float64 `json:"duration"`
}

func downloadYouTube(ctx context.Context, settings config.Transcription, source, path string) error {
	output, err := job.RunCommandWithin(ctx, 30, "yt-dlp", "--dump-json", "--no-warnings", "--no-playlist", "--", source)
	if err != nil {
		return job.Failure(ctx, youTubeFailureCode(err.Error()), "Could not validate the YouTube video.", err)
	}

	var metadata videoMetadata
	if err := json.Unmarshal(output, &metadata); err != nil {
		return job.Failure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not read YouTube video metadata.", err)
	}
	if metadata.IsLive || slices.Contains([]string{"is_live", "is_upcoming", "post_live", "was_live"}, metadata.LiveStatus) {
		return job.Failure(ctx, "YOUTUBE_LIVE", "Livestreams and stream recordings cannot be transcribed.", errors.New("YouTube video has a live status"))
	}
	if metadata.Duration != nil && *metadata.Duration > float64(settings.YoutubeMaxDurationSeconds) {
		return job.Failure(ctx, "YOUTUBE_TOO_LONG", "The YouTube video exceeds the allowed duration.", errors.New("YouTube video too long"))
	}
	const videoFormat = "bestvideo[height<=1080]+bestaudio/best[height<=1080]/best"
	_, err = job.RunCommandWithin(ctx, settings.YoutubeDownloadTimeoutSeconds, "yt-dlp", "-f", videoFormat,
		"--merge-output-format", "mp4", "--no-warnings", "--no-playlist", "-o", path, "--", source)
	if err != nil {
		return job.Failure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not download the YouTube video.", err)
	}
	fileInfo, err := os.Stat(path)
	if err != nil {
		return job.Failure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not download the YouTube video.", err)
	}
	if fileInfo.Size() == 0 {
		return job.Failure(ctx, "YOUTUBE_DOWNLOAD_FAILED", "Could not download the YouTube video.", errors.New("yt-dlp produced an empty file"))
	}
	return nil
}

var unavailablePattern = regexp.MustCompile(`video unavailable|removed|age[- ]restricted|not available in your country|sign in`)

func youTubeFailureCode(message string) string {
	message = strings.ToLower(message)
	switch {
	case strings.Contains(message, "private video"):
		return "YOUTUBE_PRIVATE"
	case unavailablePattern.MatchString(message):
		return "YOUTUBE_UNAVAILABLE"
	default:
		return "YOUTUBE_DOWNLOAD_FAILED"
	}
}
