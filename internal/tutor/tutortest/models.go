package tutortest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/llm"
)

type Models struct {
	Model     llm.Model
	OnResolve func(llm.Role) (llm.Model, error)
	OnChat    func(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

func (m Models) Resolve(role llm.Role) (llm.Model, error) {
	if m.OnResolve != nil {
		return m.OnResolve(role)
	}
	return m.Model, nil
}

func (m Models) Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
	return m.OnChat(ctx, request)
}

func Reply(request llm.ChatRequest, text string, calls ...llm.ToolCall) llm.ChatResult {
	return llm.ChatResult{
		Text: text, Calls: calls,
		Usage: []llm.Usage{{Model: "test-model", PipelineID: request.PipelineID, NumInputTokens: 128, NumOutputTokens: 16}},
	}
}
