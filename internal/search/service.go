package search

// This file contains the service and what it needs from others.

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

// modelClient is the part of [llm.Client] that the search uses. The interface
// allows tests without a provider.
type modelClient interface {
	// Resolve returns the model for a role.
	Resolve(role llm.Role) (llm.Model, error)
	// Embed returns a vector for each text.
	Embed(ctx context.Context, role llm.Role, texts []string, isQuery bool) ([][]float32, error)
	// Rerank sorts documents by relevance.
	Rerank(ctx context.Context, role llm.Role, query string, documents []string, topN int) ([]llm.RankedDocument, error)
	// Chat asks a language model.
	Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error)
}

// database is the part of [vector.Client] that the search uses.
type database interface {
	// Search returns the rows that match a query.
	Search(ctx context.Context, collection string, query vector.Query) ([]vector.Hit, error)
	// InstanceFilter returns the filter for an installation.
	InstanceFilter(collection, baseURL string) vector.Filter
}

// queryClassifier is [intent.Classifier]. The interface allows tests without
// its native library.
type queryClassifier interface {
	// Classify decides whether a query needs an answer.
	Classify(ctx context.Context, query string) intent.Intent
	// WarmUp loads the classifier.
	WarmUp(ctx context.Context)
	// Close releases it.
	Close() error
}

// Service searches course content. One service is used by all requests at the
// same time.
type Service struct {
	cfg    *config.Config
	db     database
	models modelClient
	intent queryClassifier

	// rerankerMu protects rerankerPausedUntil.
	rerankerMu sync.Mutex
	// rerankerPausedUntil contains the end of the pause for each reranker that
	// has failed, by the ID of the model.
	rerankerPausedUntil map[string]time.Time
}

// New returns a service. INTENT_MODEL_DIR and INTENT_ONNX_LIBRARY are the paths
// of the classifier and its library. Call [Service.Close] at the end.
func New(cfg *config.Config, db *vector.Client, models *llm.Client) *Service {
	return &Service{
		cfg:    cfg,
		db:     db,
		models: models,
		intent: intent.New(os.Getenv("INTENT_MODEL_DIR"), os.Getenv("INTENT_ONNX_LIBRARY")),
	}
}

// WarmUp loads the classifier, so that the first global search is not slower
// than the others.
func (s *Service) WarmUp(ctx context.Context) { s.intent.WarmUp(ctx) }

// Close releases the classifier. The database and the models belong to the
// caller.
func (s *Service) Close() error { return s.intent.Close() }

// embedQuery returns the vector of a question. If useInstruction is true, the
// instruction of the model is added, see [config.Model].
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
