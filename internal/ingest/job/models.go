package job

// This file calls the models.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

// MaxOutputTokens only stops a model that does not end. No prompt asks for so
// much text.
const MaxOutputTokens = 16000

// SlidePipeline is the pipeline in llm_configuration that reads slides.
const SlidePipeline = "lecture_unit_page_ingestion_pipeline"

// Names for the models that work on a video.
const (
	// TranscriptPipeline is the pipeline in llm_configuration for transcripts
	// and for the slide numbers in a video.
	TranscriptPipeline = "transcription_ingestion_pipeline"
	// TranscriptBilling is the name under which Artemis books the cost for
	// both.
	TranscriptBilling = "IRIS_VIDEO_TRANSCRIPTION_INGESTION"
)

// Models is the part of [llm.Client] that an ingestion uses. The interface
// allows tests without a provider.
type Models interface {
	// Chat asks a language model.
	Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error)
	// Embed returns a vector for each text. isQuery is false for content.
	Embed(ctx context.Context, role llm.Role, texts []string, isQuery bool) ([][]float32, error)
	// Transcribe turns an audio file into text.
	Transcribe(ctx context.Context, path, language, prompt string) (llm.Transcript, error)
}

// ModelRole returns the role for a job. Only the pipelines for slides and FAQs
// have variants, the others always use "default".
func ModelRole(settings api.PipelineExecutionSettingsDTO, pipeline, name string) llm.Role {
	role := llm.Role{Pipeline: pipeline, Variant: "default", Name: name, Local: api.Value(settings.Selection) == "LOCAL_AI"}
	if pipeline == "lecture_unit_page_ingestion_pipeline" || pipeline == "faq_ingestion_pipeline" {
		if variant := api.Value(settings.Variant); variant != "" {
			role.Variant = variant
		}
	}
	return role
}

// AskModel sends a request and returns the text without surrounding space. The
// usage is recorded, also with an error.
func (p *Progress) AskModel(ctx context.Context, models Models, request llm.ChatRequest) (string, error) {
	result, err := models.Chat(ctx, request)
	p.record(result.Usage)
	return strings.TrimSpace(result.Text), err
}

// Summarize sends a prompt with the settings for all summaries. The result can
// be empty, which is not an error.
func (p *Progress) Summarize(ctx context.Context, models Models, role llm.Role, pipelineID, prompt string) (string, error) {
	text, err := p.AskModel(ctx, models, llm.ChatRequest{
		Role: role, PipelineID: pipelineID, MaxTokens: MaxOutputTokens, Temperature: api.Ptr(0.0),
		Messages: []llm.Message{{"role": "system", "content": prompt}},
	})
	if err == nil && text == "" {
		// A reasoning model can spend its whole output limit before it answers.
		// The slide text itself stays searchable.
		slog.WarnContext(ctx, "Model returned an empty summary", "pipeline_role", role.Pipeline)
	}
	return text, err
}

// EmbedObjects sets the vectors of the objects. The text comes from the
// property textField.
//
// It reports stage while it works. progress can be nil, then nothing is
// reported.
func EmbedObjects(ctx context.Context, models Models, progress *Progress, stage string, role llm.Role, objects []vector.Object, textField string) error {
	// One request for each text would be slow, and one for all could be too
	// large.
	const batchSize = 32
	for batchStart := 0; batchStart < len(objects); batchStart += batchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		batchEnd := min(batchStart+batchSize, len(objects))
		texts := make([]string, batchEnd-batchStart)
		for i := range texts {
			texts[i], _ = objects[batchStart+i].Properties[textField].(string)
		}
		if progress != nil {
			progress.ReportStageProgress(stage, batchStart, len(objects))
		}
		vectors, err := models.Embed(ctx, role, texts, false)
		if err != nil {
			return err
		}
		if len(vectors) != len(texts) {
			return fmt.Errorf("model returned %d vectors for %d texts", len(vectors), len(texts))
		}
		for i, embedding := range vectors {
			if len(embedding) == 0 {
				return fmt.Errorf("model returned an empty embedding")
			}
			objects[batchStart+i].Vector = embedding
		}
	}
	return nil
}
