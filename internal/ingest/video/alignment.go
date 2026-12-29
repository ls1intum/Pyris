package video

// This file finds out which slide is shown while something is said.

import (
	"context"
	"encoding/base64"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/llm"
)

// digitsPattern finds a number in an answer.
var digitsPattern = regexp.MustCompile(`\d+`)

// alignToSlides returns a copy of segments with slide numbers. A segment
// without a visible number gets -1.
//
// Asking a model for every segment would be slow and expensive. It reads one
// frame in 50 first. If two neighboring results are equal, everything between
// them has the same number. Otherwise, the frame in the middle is read, and
// both halves are treated the same way.
//
// A frame that cannot be read is no error. The segment gets the number of the
// one before.
func (t *Transcriber) alignToSlides(ctx context.Context, progress *job.Progress, settings api.PipelineExecutionSettingsDTO, path string, segments []api.TranscriptionSegmentDTO) ([]api.TranscriptionSegmentDTO, error) {
	aligned := slices.Clone(segments)
	if aligned == nil {
		aligned = []api.TranscriptionSegmentDTO{}
	}
	progress.ReportStageProgress("aligning-slides", 0, len(aligned))
	if len(aligned) == 0 {
		return aligned, nil
	}

	// 0 means that the number is not known yet, -1 that the frame shows none.
	slideNumbers := make([]int, len(aligned))
	isChecked := make([]bool, len(aligned))
	checkedCount := 0
	readSlideNumber := func(i int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if isChecked[i] {
			return nil
		}
		isChecked[i] = true
		checkedCount++
		defer func() { progress.ReportStageProgress("aligning-slides", checkedCount, len(aligned)) }()
		start, end := aligned[i].StartTime, aligned[i].EndTime
		if i+1 < len(aligned) {
			end = aligned[i+1].StartTime
		}
		// The first moment of a segment can show the change between two slides.
		timestamp := max(0, start+0.2*max(0, end-start))
		// The model sees the lower half of the frame, where the number usually
		// is.
		image, err := job.RunCommandWithin(ctx, t.Config.Transcription.ExtractAudioTimeoutSeconds, "ffmpeg", "-nostdin",
			"-hide_banner", "-loglevel", "error", "-ss", strconv.FormatFloat(timestamp, 'f', 6, 64),
			"-i", path, "-frames:v", "1", "-vf", "crop=iw:ih/2:0:ih/2", "-q:v", "2", "-f", "image2pipe", "-vcodec", "mjpeg", "-")
		if err != nil || len(image) == 0 {
			return ctx.Err()
		}
		answer, err := progress.AskModel(ctx, t.Models, llm.ChatRequest{
			Role: job.ModelRole(settings, job.TranscriptPipeline, "vision_chat"), PipelineID: job.TranscriptBilling, Temperature: api.Ptr(0.0),
			Messages: []llm.Message{
				{"role": "system", "content": slideNumberPrompt},
				llm.ImageMessage("", base64.StdEncoding.EncodeToString(image)),
			},
		})
		if err == nil {
			slideNumbers[i] = parseSlideNumber(answer)
		}
		return ctx.Err()
	}

	var anchors []int
	for i := 0; i < len(aligned); i += 50 {
		anchors = append(anchors, i)
	}
	if last := len(aligned) - 1; anchors[len(anchors)-1] != last {
		anchors = append(anchors, last)
	}
	for _, i := range anchors {
		if err := readSlideNumber(i); err != nil {
			return nil, err
		}
	}
	var fillBetween func(int, int) error
	fillBetween = func(left, right int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if right-left <= 1 {
			return nil
		}
		// Two frames without a number prove nothing about the frames between
		// them.
		if slideNumbers[left] > 0 && slideNumbers[left] == slideNumbers[right] {
			for i := left + 1; i < right; i++ {
				if !isChecked[i] {
					isChecked[i] = true
					checkedCount++
				}
				if slideNumbers[i] == 0 {
					slideNumbers[i] = slideNumbers[left]
				}
			}
			progress.ReportStageProgress("aligning-slides", checkedCount, len(aligned))
			return nil
		}
		middle := left + (right-left)/2
		if err := readSlideNumber(middle); err != nil {
			return err
		}
		if err := fillBetween(left, middle); err != nil {
			return err
		}
		return fillBetween(middle, right)
	}
	for i := 1; i < len(anchors); i++ {
		if err := fillBetween(anchors[i-1], anchors[i]); err != nil {
			return nil, err
		}
	}
	currentSlide := -1
	for i := range aligned {
		if slideNumbers[i] != 0 {
			currentSlide = slideNumbers[i]
		}
		aligned[i].SlideNumber = api.Ptr(currentSlide)
		aligned[i].Text = strings.TrimSpace(aligned[i].Text)
	}
	return aligned, ctx.Err()
}

// parseSlideNumber returns the number in an answer, -1 if the model sees none,
// and 0 if the answer cannot be understood.
func parseSlideNumber(answer string) int {
	cleaned := strings.ToLower(strings.TrimSpace(answer))
	if strings.Contains(cleaned, "null") || strings.Contains(cleaned, "unknown") || strings.HasPrefix(cleaned, "-") {
		return -1
	}
	number, err := strconv.Atoi(digitsPattern.FindString(cleaned))
	if err != nil {
		return 0
	}
	if number < 1 {
		return -1
	}
	return number
}

// slideNumberPrompt asks for the number in a frame.
const slideNumberPrompt = "You are an AI that reads slide numbers from images of presentation slides. " +
	"Respond only with the slide number as an integer, or 'null' if no slide number is visible. " +
	"If the image does not look like a presentation slide, respond with 'null'."
