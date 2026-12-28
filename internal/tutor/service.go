// Package tutor implements Iris chat and teaching pipelines.
package tutor

import (
	"context"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type modelClient interface {
	Resolve(llm.Role) (llm.Model, error)
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

type courseRetrieval interface {
	MCQMaterial(context.Context, material.Scope) (string, error)
	RetrieveLecture(context.Context, material.Scope, string, bool) (material.LectureContent, error)
	ContextContent(context.Context, material.Scope, []material.SlidePosition, []material.VideoPosition) (material.LectureContent, error)
	CourseMaterialLanguage(context.Context, material.Scope) (string, error)
	HasLectures(context.Context, material.Scope) bool
	HasFAQs(context.Context, material.Scope) bool
	RetrieveFAQs(context.Context, material.Scope, string, int, float64, bool) ([]material.FAQ, error)
}

// Service holds the shared clients. A run owns its own history, tools and usage.
type Service struct {
	models    modelClient
	retrieval courseRetrieval
}

func New(_ *config.Config, models *llm.Client, retrieval *search.Service) *Service {
	return &Service{models: models, retrieval: retrieval}
}
