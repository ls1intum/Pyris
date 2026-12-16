// Package search retrieves Artemis course material and generates global search answers.
package search

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/intent"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

type modelClient interface {
	Resolve(llm.Role) (llm.Model, error)
	Embed(context.Context, llm.Role, []string, bool) ([][]float32, error)
	Rerank(context.Context, llm.Role, string, []string, int) ([]llm.Rank, error)
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

type database interface {
	Search(context.Context, string, vector.Query) ([]vector.Hit, error)
	InstanceFilter(collection, baseURL string) vector.Filter
}

type queryClassifier interface {
	Classify(context.Context, string) intent.Intent
	WarmUp(context.Context)
	Close() error
}

type Service struct {
	cfg    *config.Config
	db     database
	models modelClient
	intent queryClassifier

	// Chat retries a failed optional reranker after the Python cooldown.
	rerankMu       sync.Mutex
	rerankFailures map[string]time.Time
}

func New(cfg *config.Config, db *vector.Client, models *llm.Client) *Service {
	return &Service{
		cfg:    cfg,
		db:     db,
		models: models,
		intent: intent.New(os.Getenv("INTENT_MODEL_DIR"), os.Getenv("INTENT_ONNX_LIBRARY")),
	}
}

func (s *Service) WarmIntent(ctx context.Context) { s.intent.WarmUp(ctx) }

func (s *Service) Close() error { return s.intent.Close() }

type Scope struct {
	BaseURL                  string
	CourseID                 int
	LectureID, LectureUnitID *int
}

func (s Scope) valid() bool {
	return s.CourseID != 0 && strings.TrimSpace(s.BaseURL) != ""
}

func (s Scope) matches(properties map[string]any) bool {
	return properties["base_url"] == s.BaseURL &&
		properties["course_id"] == s.CourseID &&
		(s.LectureID == nil || properties["lecture_id"] == *s.LectureID) &&
		(s.LectureUnitID == nil || properties["lecture_unit_id"] == *s.LectureUnitID)
}

func (s *Service) scopeFilter(collection string, scope Scope) vector.Filter {
	filters := []vector.Filter{
		s.db.InstanceFilter(collection, scope.BaseURL),
		vector.Equal("course_id", scope.CourseID),
	}
	if scope.LectureID != nil {
		filters = append(filters, vector.Equal("lecture_id", *scope.LectureID))
	}
	if scope.LectureUnitID != nil {
		filters = append(filters, vector.Equal("lecture_unit_id", *scope.LectureUnitID))
	}
	return vector.And(filters...)
}

func (s *Service) embedQuery(ctx context.Context, role llm.Role, query string, instruction bool) ([]float32, error) {
	vectors, err := s.models.Embed(ctx, role, []string{query}, instruction)
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, errors.New("query embedding returned no vector")
	}
	return vectors[0], nil
}
