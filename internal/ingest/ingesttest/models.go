package ingesttest

// This file replaces the models.

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/llm"
)

// Models answers like real models and counts the requests. A function that is
// nil is replaced by a fixed answer.
type Models struct {
	// OnChat answers a request to a language model.
	OnChat func(context.Context, llm.ChatRequest) (llm.ChatResult, error)
	// OnEmbed returns the vectors for texts.
	OnEmbed func([]string) ([][]float32, error)
	// OnTranscribe returns the transcript of an audio file. Without it, a
	// request fails.
	OnTranscribe func(context.Context, string) (llm.Transcript, error)
	ChatCalls    atomic.Int64
	// VisionCalls counts the requests that read a slide. They are also part of
	// ChatCalls.
	VisionCalls     atomic.Int64
	EmbedCalls      atomic.Int64
	TranscribeCalls atomic.Int64
}

// Chat returns an answer that fits the role: a slide number, the description of
// a slide, its text, or a summary.
func (m *Models) Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
	m.ChatCalls.Add(1)
	if request.ResponseFormat != nil {
		m.VisionCalls.Add(1)
	}
	if m.OnChat != nil {
		return m.OnChat(ctx, request)
	}
	switch {
	case request.Role.Name == "vision_chat":
		return llm.ChatResult{Text: "1"}, nil
	case request.ResponseFormat != nil:
		return llm.ChatResult{Text: `{"display_page_number":1,"academic_description":"This slide explains type systems."}`}, nil
	case request.Role.Pipeline == job.SlidePipeline:
		return llm.ChatResult{Text: strings.Repeat("Type systems ensure values have predictable behavior. ", 12)}, nil
	default:
		return llm.ChatResult{Text: "A verified summary of type systems."}, nil
	}
}

// Embed returns the same vector for every text.
func (m *Models) Embed(_ context.Context, _ llm.Role, texts []string, _ bool) ([][]float32, error) {
	m.EmbedCalls.Add(1)
	if m.OnEmbed != nil {
		return m.OnEmbed(texts)
	}
	embeddings := make([][]float32, len(texts))
	for i := range texts {
		embeddings[i] = []float32{1, 0.1, 0.2}
	}
	return embeddings, nil
}

// Transcribe calls OnTranscribe.
func (m *Models) Transcribe(ctx context.Context, path, _, _ string) (llm.Transcript, error) {
	m.TranscribeCalls.Add(1)
	if m.OnTranscribe != nil {
		return m.OnTranscribe(ctx, path)
	}
	return llm.Transcript{}, errors.New("unexpected Whisper request")
}
