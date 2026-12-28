package video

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

var digits = regexp.MustCompile(`\d+`)

func (s *Transcriber) alignVideo(ctx context.Context, p *job.Progress, settings api.PipelineExecutionSettingsDTO, path string, raw []api.TranscriptionSegmentDTO) ([]api.TranscriptionSegmentDTO, error) {
	out := slices.Clone(raw)
	if out == nil {
		out = []api.TranscriptionSegmentDTO{}
	}
	p.Stage("aligning-slides", 0, len(out))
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
		defer func() { p.Stage("aligning-slides", progress, len(out)) }()
		start, end := out[i].StartTime, out[i].EndTime
		if i+1 < len(out) {
			end = out[i+1].StartTime
		}
		timestamp := max(0, start+0.2*max(0, end-start))
		image, err := job.CommandWithin(ctx, s.Config.Transcription.ExtractAudioTimeoutSeconds, "ffmpeg", "-nostdin",
			"-hide_banner", "-loglevel", "error", "-ss", strconv.FormatFloat(timestamp, 'f', 6, 64),
			"-i", path, "-frames:v", "1", "-vf", "crop=iw:ih/2:0:ih/2", "-q:v", "2", "-f", "image2pipe", "-vcodec", "mjpeg", "-")
		if err != nil || len(image) == 0 {
			return ctx.Err()
		}
		answer, err := p.Chat(ctx, s.Models, llm.ChatRequest{
			Role: job.Role(settings, job.TranscriptPipeline, "vision_chat"), PipelineID: job.TranscriptBilling, Temperature: api.Ptr(0.0),
			Messages: []llm.Message{
				{"role": "system", "content": videoSlideNumberPrompt},
				llm.ImageMessage("", base64.StdEncoding.EncodeToString(image)),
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
			p.Stage("aligning-slides", progress, len(out))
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
