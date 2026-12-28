package video

// This file downloads videos from YouTube.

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

// videoMetadata is the part of the output of yt-dlp that decides whether a
// video can be used.
type videoMetadata struct {
	IsLive bool `json:"is_live"`
	// LiveStatus is for example "not_live" or "was_live".
	LiveStatus string `json:"live_status"`
	// Duration is in seconds. It is nil if YouTube does not know it.
	Duration *float64 `json:"duration"`
}

// downloadYouTube checks a video and writes it to path. Live streams and long
// videos are rejected before the download. The code of the error tells the
// instructor what is wrong.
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

// unavailablePattern matches the messages of yt-dlp for videos that nobody can
// watch without signing in, or that do not exist.
var unavailablePattern = regexp.MustCompile(`video unavailable|removed|age[- ]restricted|not available in your country|sign in`)

// youTubeFailureCode returns the code for a message of yt-dlp.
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
