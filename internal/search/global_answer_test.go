package search

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/entity"
	"github.com/ls1intum/Pyris/internal/search/intent"
)

func TestAnswerStreamSentinelAndRetry(t *testing.T) {
	reporter := &recordingReporter{}
	stream := &answerStream{downstream: reporter}
	for _, delta := range []string{" ", "!n", "on", "e!"} {
		stream.delta(delta)
	}
	if len(reporter.deltas) != 0 {
		t.Fatalf("sentinel streamed to Artemis: %v", reporter.deltas)
	}
	stream.reset()
	stream.delta("Stack.")
	stream.reset()
	stream.delta("Queue.")
	if reporter.resets != 1 || !slices.Equal(reporter.deltas, []string{"Stack.", "Queue."}) {
		t.Fatalf("retry sequence = %v, resets=%d", reporter.deltas, reporter.resets)
	}
}

type searchModels struct {
	calls      []llm.ChatRequest
	outcomes   []llm.ChatResult
	chatErrors []error
	ranks      []llm.Rank
	rerankErr  error
	model      llm.Model
}

func (s *searchModels) Resolve(llm.Role) (llm.Model, error) { return s.model, nil }

func (s *searchModels) Embed(context.Context, llm.Role, []string, bool) ([][]float32, error) {
	return nil, errors.New("unexpected embedding")
}

func (s *searchModels) Rerank(context.Context, llm.Role, string, []string, int) ([]llm.Rank, error) {
	return s.ranks, s.rerankErr
}

func (s *searchModels) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
	index := len(s.calls)
	s.calls = append(s.calls, req)
	if index >= len(s.outcomes) {
		return llm.ChatResult{}, errors.New("unexpected answer request")
	}
	if req.OnDelta != nil && s.outcomes[index].Text != "" {
		req.OnDelta(s.outcomes[index].Text)
	}
	if index < len(s.chatErrors) {
		return s.outcomes[index], s.chatErrors[index]
	}
	return s.outcomes[index], nil
}

func TestGlobalRefusalFallbackAndBudget(t *testing.T) {
	candidate := api.EntityCandidateDTO{EntityType: "exam", Title: api.Ptr("Midterm"), EntityId: api.Ptr(1)}
	usage := []llm.Usage{{NumOutputTokens: 25, PipelineID: globalBillingPipeline}}
	request := api.GlobalSearchRequestDTO{
		Query: "where can I find the midterm?", SearchesNothing: api.Ptr(true),
		Settings:         api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://artemis.invalid", StreamResponse: api.Ptr(true)},
		EntityCandidates: api.Ptr([]api.EntityCandidateDTO{candidate}),
	}
	tests := []struct {
		name         string
		outcomes     []llm.ChatResult
		errors       []error
		score        float64
		wantText     string
		wantEntities int
		wantReset    int
	}{
		{"deliberate refusal", []llm.ChatResult{{Text: "!none!", Usage: usage}}, nil, .8, "", 0, 0},
		{"flaky null retries once with navigation", []llm.ChatResult{
			{Text: "Unattributed draft.", Usage: usage}, {Text: "See the **Midterm**.[1]", Usage: usage},
		}, nil, .8, "See the **Midterm**.[1]", 1, 1},
		{"low score goes directly to navigation", []llm.ChatResult{{Text: "See the **Midterm**.[1]", Usage: usage}}, nil, .01, "See the **Midterm**.[1]", 1, 0},
		{"incomplete response retains sources", []llm.ChatResult{{Text: "Draft.", Usage: usage}}, []error{llm.ErrIncomplete}, .8, "", 1, 1},
		{"empty text at output limit retains sources", []llm.ChatResult{{FinishReason: "length", Usage: usage}}, nil, .8, "", 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Defaults()
			models := &searchModels{
				outcomes: tt.outcomes, chatErrors: tt.errors,
				model: llm.Model{RerankFloorCalibrated: true}, ranks: []llm.Rank{{Index: 0, Score: tt.score}},
			}
			s := Service{cfg: &cfg, models: models, intent: fixedIntent(intent.TriggerAI)}
			reporter := &recordingReporter{}
			fields, err := s.Global(t.Context(), request, reporter)
			if err != nil {
				t.Fatal(err)
			}
			if api.Value(fields["answer"].(*string)) != tt.wantText || len(fields["entitySources"].([]entity.Source)) != tt.wantEntities ||
				len(fields["tokens"].([]llm.Usage)) != len(tt.outcomes) || reporter.resets != tt.wantReset {
				t.Fatalf("result = %#v; reporter=%#v", fields, reporter)
			}
			if len(models.calls) != len(tt.outcomes) {
				t.Fatalf("answer invoked %d times", len(models.calls))
			}
			for i, call := range models.calls {
				wantNavigation := tt.score < cfg.GlobalSearchRerankFloor || i > 0
				if call.PipelineID != globalBillingPipeline || call.MaxTokens != globalAnswerBudget ||
					(call.Messages[0]["content"] == navigatePrompt) != wantNavigation || (call.OnDelta != nil) != (i == 0) {
					t.Fatalf("incorrect request %d: %#v", i, call)
				}
			}
		})
	}
}
