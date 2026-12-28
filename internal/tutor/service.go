// Package tutor implements Iris chat and teaching pipelines.
package tutor

import (
	"context"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

type modelClient interface {
	Resolve(llm.Role) (llm.Model, error)
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

type courseRetrieval interface {
	MCQMaterial(context.Context, search.Scope) (string, error)
	RetrieveLecture(context.Context, search.Scope, string, bool) (search.LectureContent, error)
	ContextContent(context.Context, search.Scope, []search.ContextPage, []search.ContextTimestamp) (search.LectureContent, error)
	CourseMaterialLanguage(context.Context, search.Scope) (string, error)
	HasLectures(context.Context, search.Scope) bool
	HasFAQs(context.Context, search.Scope) bool
	RetrieveFAQs(context.Context, search.Scope, string, int, float64, bool) ([]search.FAQ, error)
}

// Service holds the shared clients. A run owns its own history, tools and usage.
type Service struct {
	models    modelClient
	retrieval courseRetrieval
}

func New(_ *config.Config, models *llm.Client, retrieval *search.Service) *Service {
	return &Service{models: models, retrieval: retrieval}
}
