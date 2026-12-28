package tutor

import (
	"context"

	"github.com/ls1intum/Pyris/internal/llm"
)

type scriptedModels struct {
	model   llm.Model
	resolve func(llm.Role) (llm.Model, error)
	answer  func(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

func (m scriptedModels) Resolve(role llm.Role) (llm.Model, error) {
	if m.resolve != nil {
		return m.resolve(role)
	}
	return m.model, nil
}

func (m scriptedModels) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
	return m.answer(ctx, req)
}

func reply(req llm.ChatRequest, text string, calls ...llm.ToolCall) llm.ChatResult {
	return llm.ChatResult{
		Text: text, Calls: calls,
		Usage: []llm.Usage{{Model: "test-model", PipelineID: req.PipelineID, NumInputTokens: 128, NumOutputTokens: 16}},
	}
}
