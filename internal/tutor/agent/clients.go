package agent

import (
	"context"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type ModelClient interface {
	Resolve(llm.Role) (llm.Model, error)
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

type CourseRetrieval interface {
	MCQMaterial(context.Context, material.Scope) (string, error)
	RetrieveLecture(context.Context, material.Scope, string, bool) (material.LectureContent, error)
	ContextContent(context.Context, material.Scope, []material.SlidePosition, []material.VideoPosition) (material.LectureContent, error)
	CourseMaterialLanguage(context.Context, material.Scope) (string, error)
	HasLectures(context.Context, material.Scope) bool
	HasFAQs(context.Context, material.Scope) bool
	RetrieveFAQs(context.Context, material.Scope, string, int, float64, bool) ([]material.FAQ, error)
}

// clients holds the shared clients. A run owns its own history, tools and usage.
type Clients struct {
	Models    ModelClient
	Retrieval CourseRetrieval
}
