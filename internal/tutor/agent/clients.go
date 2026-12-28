package agent

// This file describes what the pipelines need from the rest of Pyris.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

// ModelClient is the part of [llm.Client] that the pipelines use. The interface
// allows tests without a provider.
type ModelClient interface {
	// Resolve returns the model for a role.
	Resolve(role llm.Role) (llm.Model, error)
	// Chat asks a language model.
	Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error)
}

// CourseRetrieval is the access to the content of a course. Package search
// implements it. The interface keeps the pipelines independent of the database,
// and package search needs nothing from tutor.
type CourseRetrieval interface {
	// QuizMaterial returns slide texts as a basis for questions.
	QuizMaterial(ctx context.Context, scope material.Scope) (string, error)
	// RetrieveLecture searches slides, summaries and transcripts.
	RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error)
	// ContentAt returns the content at known positions.
	ContentAt(ctx context.Context, scope material.Scope, slides []material.SlidePosition, videos []material.VideoPosition) (material.LectureContent, error)
	// CourseMaterialLanguage returns the language code of the lectures, or an
	// empty string.
	CourseMaterialLanguage(ctx context.Context, scope material.Scope) (string, error)
	// HasLectures reports whether a search for lectures makes sense.
	HasLectures(ctx context.Context, scope material.Scope) bool
	// HasFAQs reports whether a search for FAQs makes sense.
	HasFAQs(ctx context.Context, scope material.Scope) bool
	// RetrieveFAQs returns the best FAQs. alpha is the weight of the vector.
	RetrieveFAQs(ctx context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error)
}

// Clients contains what all runs share. History, tools and usage belong to a
// single run.
type Clients struct {
	Models    ModelClient
	Retrieval CourseRetrieval
}
