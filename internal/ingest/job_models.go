package ingest

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const emergencyMaxTokens = 16000

func (s *Service) think(ctx context.Context, progress *runProgress, request llm.ChatRequest) (string, error) {
	resp, err := s.models.Chat(ctx, request)
	progress.record(resp.Usage)
	return strings.TrimSpace(resp.Text), err
}

func (s *Service) summarize(ctx context.Context, p *runProgress, model llm.Role, pipelineID, prompt string) (string, error) {
	text, err := s.think(ctx, p, llm.ChatRequest{
		Role: model, PipelineID: pipelineID, MaxTokens: emergencyMaxTokens, Temperature: api.Ptr(0.0),
		Messages: []llm.Message{{"role": "system", "content": prompt}},
	})
	if err == nil && text == "" {
		// A reasoning model can spend its whole output limit before it answers.
		// The slide text itself stays searchable.
		slog.WarnContext(ctx, "Model returned an empty summary", "pipeline_role", model.Pipeline)
	}
	return text, err
}

func (s *Service) embedObjects(ctx context.Context, p *runProgress, stage string, model llm.Role, objects []vector.Object, textField string) error {
	// Keep provider requests bounded while amortizing the network round trip.
	const batchSize = 32
	for start := 0; start < len(objects); start += batchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+batchSize, len(objects))
		texts := make([]string, end-start)
		for j := range texts {
			texts[j], _ = objects[start+j].Properties[textField].(string)
		}
		if p != nil {
			p.stage(stage, start, len(objects))
		}
		vectors, err := s.models.Embed(ctx, model, texts, false)
		if err != nil {
			return err
		}
		if len(vectors) != len(texts) {
			return fmt.Errorf("model returned %d vectors for %d texts", len(vectors), len(texts))
		}
		for j, embedding := range vectors {
			if len(embedding) == 0 {
				return fmt.Errorf("model returned an empty embedding")
			}
			objects[start+j].Vector = embedding
		}
	}
	return nil
}

type models interface {
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
	Embed(context.Context, llm.Role, []string, bool) ([][]float32, error)
	Transcribe(context.Context, string, string, string) (llm.Transcript, error)
}

func role(settings api.PipelineExecutionSettingsDTO, pipeline, name string) llm.Role {
	options := llm.Role{Pipeline: pipeline, Variant: "default", Name: name, Local: api.Value(settings.Selection) == "LOCAL_AI"}
	if pipeline == "lecture_unit_page_ingestion_pipeline" || pipeline == "faq_ingestion_pipeline" {
		if variant := api.Value(settings.Variant); variant != "" {
			options.Variant = variant
		}
	}
	return options
}
