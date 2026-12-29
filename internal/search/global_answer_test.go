package search

// This file tests the answer to a global search with prepared replies of the
// models.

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

// TestAnswerStreamSentinelAndRetry makes sure that a refusal never appears in
// the draft, also if it arrives in parts, and that a repeated request starts
// with an empty draft.
func TestAnswerStreamSentinelAndRetry(t *testing.T) {
	reporter := &recordingReporter{}
	stream := &answerStream{reporter: reporter}
	for _, delta := range []string{" ", "!n", "on", "e!"} {
		stream.appendText(delta)
	}
	if len(reporter.deltas) != 0 {
		t.Fatalf("sentinel streamed to Artemis: %v", reporter.deltas)
	}
	stream.reset()
	stream.appendText("Stack.")
	stream.reset()
	stream.appendText("Queue.")
	if reporter.resets != 1 || !slices.Equal(reporter.deltas, []string{"Stack.", "Queue."}) {
		t.Fatalf("retry sequence = %v, resets=%d", reporter.deltas, reporter.resets)
	}
}

// scriptedModels replaces the models. It returns outcomes one after the other
// and records the requests.
type scriptedModels struct {
	calls      []llm.ChatRequest
	outcomes   []llm.ChatResult
	chatErrors []error
	ranks      []llm.RankedDocument
	rerankErr  error
	model      llm.Model
}

// Resolve returns the same model for every role.
func (s *scriptedModels) Resolve(llm.Role) (llm.Model, error) { return s.model, nil }

// Embed fails, because these tests search in no course.
func (s *scriptedModels) Embed(context.Context, llm.Role, []string, bool) ([][]float32, error) {
	return nil, errors.New("unexpected embedding")
}

// Rerank returns the prepared order.
func (s *scriptedModels) Rerank(context.Context, llm.Role, string, []string, int) ([]llm.RankedDocument, error) {
	return s.ranks, s.rerankErr
}

// Chat returns the next outcome and streams its text.
func (s *scriptedModels) Chat(_ context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
	index := len(s.calls)
	s.calls = append(s.calls, request)
	if index >= len(s.outcomes) {
		return llm.ChatResult{}, errors.New("unexpected answer request")
	}
	if request.OnDelta != nil && s.outcomes[index].Text != "" {
		request.OnDelta(s.outcomes[index].Text)
	}
	if index < len(s.chatErrors) {
		return s.outcomes[index], s.chatErrors[index]
	}
	return s.outcomes[index], nil
}

// TestGlobalRefusalFallbackAndBudget protects what happens without a proper
// answer: a refusal is final, an answer without sources leads to one attempt
// with the other prompt, a low score uses that prompt at once, and a cut answer
// still returns the sources. All calls are billed.
func TestGlobalRefusalFallbackAndBudget(t *testing.T) {
	candidate := api.EntityCandidateDTO{EntityType: "exam", Title: api.Ptr("Midterm"), EntityId: api.Ptr(1)}
	usage := []llm.Usage{{NumOutputTokens: 25, PipelineID: globalAnswerBilling}}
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
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Defaults()
			models := &scriptedModels{
				outcomes: tc.outcomes, chatErrors: tc.errors,
				model: llm.Model{RerankFloorCalibrated: true}, ranks: []llm.RankedDocument{{Index: 0, Score: tc.score}},
			}
			service := Service{cfg: &cfg, models: models, intent: fixedIntent(intent.TriggerAI)}
			reporter := &recordingReporter{}
			fields, err := service.AnswerGlobalSearch(t.Context(), request, reporter)
			if err != nil {
				t.Fatal(err)
			}
			if api.Value(fields["answer"].(*string)) != tc.wantText || len(fields["entitySources"].([]entity.Source)) != tc.wantEntities ||
				len(fields["tokens"].([]llm.Usage)) != len(tc.outcomes) || reporter.resets != tc.wantReset {
				t.Fatalf("result = %#v; reporter=%#v", fields, reporter)
			}
			if len(models.calls) != len(tc.outcomes) {
				t.Fatalf("answer invoked %d times", len(models.calls))
			}
			for i, call := range models.calls {
				wantNavigation := tc.score < cfg.GlobalSearchRerankFloor || i > 0
				if call.PipelineID != globalAnswerBilling || call.MaxTokens != maxAnswerTokens ||
					(call.Messages[0]["content"] == navigatePrompt) != wantNavigation || (call.OnDelta != nil) != (i == 0) {
					t.Fatalf("incorrect request %d: %#v", i, call)
				}
			}
		})
	}
}
