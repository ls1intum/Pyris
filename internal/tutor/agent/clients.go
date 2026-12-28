package agent

import (
	"context"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type ModelClient interface {
	Resolve(role llm.Role) (llm.Model, error)
	Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error)
}

type CourseRetrieval interface {
	QuizMaterial(ctx context.Context, scope material.Scope) (string, error)
	RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error)
	ContentAt(ctx context.Context, scope material.Scope, slides []material.SlidePosition, videos []material.VideoPosition) (material.LectureContent, error)
	CourseMaterialLanguage(ctx context.Context, scope material.Scope) (string, error)
	HasLectures(ctx context.Context, scope material.Scope) bool
	HasFAQs(ctx context.Context, scope material.Scope) bool
	RetrieveFAQs(ctx context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error)
}

// clients holds the shared clients. A run owns its own history, tools and usage.
type Clients struct {
	Models    ModelClient
	Retrieval CourseRetrieval
}
