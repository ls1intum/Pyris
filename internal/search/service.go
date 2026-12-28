// Package search retrieves Artemis course material and generates global search answers.
package search

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/intent"
	"github.com/ls1intum/Pyris/internal/vector"
)

type modelClient interface {
	Resolve(role llm.Role) (llm.Model, error)
	Embed(ctx context.Context, role llm.Role, texts []string, isQuery bool) ([][]float32, error)
	Rerank(ctx context.Context, role llm.Role, query string, documents []string, topN int) ([]llm.RankedDocument, error)
	Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error)
}

type database interface {
	Search(ctx context.Context, collection string, query vector.Query) ([]vector.Hit, error)
	InstanceFilter(collection, baseURL string) vector.Filter
}

type queryClassifier interface {
	Classify(ctx context.Context, query string) intent.Intent
	WarmUp(ctx context.Context)
	Close() error
}

type Service struct {
	cfg    *config.Config
	db     database
	models modelClient
	intent queryClassifier

	// Chat retries a failed optional reranker after the Python cooldown.
	rerankerMu          sync.Mutex
	rerankerPausedUntil map[string]time.Time
}

func New(cfg *config.Config, db *vector.Client, models *llm.Client) *Service {
	return &Service{
		cfg:    cfg,
		db:     db,
		models: models,
		intent: intent.New(os.Getenv("INTENT_MODEL_DIR"), os.Getenv("INTENT_ONNX_LIBRARY")),
	}
}

func (s *Service) WarmUp(ctx context.Context) { s.intent.WarmUp(ctx) }

func (s *Service) Close() error { return s.intent.Close() }

func (s *Service) embedQuery(ctx context.Context, role llm.Role, query string, useInstruction bool) ([]float32, error) {
	vectors, err := s.models.Embed(ctx, role, []string{query}, useInstruction)
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, errors.New("query embedding returned no vector")
	}
	return vectors[0], nil
}
