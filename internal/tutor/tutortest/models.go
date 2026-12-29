package tutortest

// This file replaces the models.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/llm"
)

// Models returns prepared answers.
type Models struct {
	// Model is returned for every role if OnResolve is nil.
	Model     llm.Model
	OnResolve func(llm.Role) (llm.Model, error)
	// OnChat answers a request. It is required if the test reaches a model.
	OnChat func(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

// Resolve calls OnResolve or returns Model.
func (m Models) Resolve(role llm.Role) (llm.Model, error) {
	if m.OnResolve != nil {
		return m.OnResolve(role)
	}
	return m.Model, nil
}

// Chat calls OnChat.
func (m Models) Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
	return m.OnChat(ctx, request)
}

// Reply returns an answer with the usage of one call, so that a test can count
// the paid calls.
func Reply(request llm.ChatRequest, text string, calls ...llm.ToolCall) llm.ChatResult {
	return llm.ChatResult{
		Text: text, Calls: calls,
		Usage: []llm.Usage{{Model: "test-model", PipelineID: request.PipelineID, NumInputTokens: 128, NumOutputTokens: 16}},
	}
}
