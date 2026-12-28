package ingest

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/ls1intum/Pyris/internal/llm"
)

type fakeModels struct {
	chat     func(context.Context, llm.ChatRequest) (llm.ChatResult, error)
	embed    func([]string) ([][]float32, error)
	whisper  func(context.Context, string) (llm.Transcript, error)
	calls    atomic.Int64
	visions  atomic.Int64
	embeds   atomic.Int64
	whispers atomic.Int64
}

func (m *fakeModels) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
	m.calls.Add(1)
	if req.ResponseFormat != nil {
		m.visions.Add(1)
	}
	if m.chat != nil {
		return m.chat(ctx, req)
	}
	switch {
	case req.Role.Name == "vision_chat":
		return llm.ChatResult{Text: "1"}, nil
	case req.ResponseFormat != nil:
		return llm.ChatResult{Text: `{"display_page_number":1,"academic_description":"This slide explains type systems."}`}, nil
	case req.Role.Pipeline == pdfPipeline:
		return llm.ChatResult{Text: strings.Repeat("Type systems ensure values have predictable behavior. ", 12)}, nil
	default:
		return llm.ChatResult{Text: "A verified summary of type systems."}, nil
	}
}

func (m *fakeModels) Embed(_ context.Context, _ llm.Role, texts []string, _ bool) ([][]float32, error) {
	m.embeds.Add(1)
	if m.embed != nil {
		return m.embed(texts)
	}
	embeddings := make([][]float32, len(texts))
	for i := range texts {
		embeddings[i] = []float32{1, 0.1, 0.2}
	}
	return embeddings, nil
}

func (m *fakeModels) Transcribe(ctx context.Context, path, _, _ string) (llm.Transcript, error) {
	m.whispers.Add(1)
	if m.whisper != nil {
		return m.whisper(ctx, path)
	}
	return llm.Transcript{}, errors.New("unexpected Whisper request")
}
