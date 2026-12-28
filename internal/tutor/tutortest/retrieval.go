package tutortest

// This file replaces the course content.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/search/material"
)

// Retrieval returns prepared content. A function has to be set only if the test
// needs it.
type Retrieval struct {
	// Lectures is the answer of HasLectures.
	Lectures bool
	// FAQs is the answer of HasFAQs.
	FAQs bool
	// Language is the language of the lectures as it is stored.
	Language          string
	OnRetrieveLecture func(context.Context, material.Scope, string, bool) (material.LectureContent, error)
	OnContentAt       func(material.Scope, []material.SlidePosition, []material.VideoPosition) material.LectureContent
	OnRetrieveFAQs    func(material.Scope, string, int, float64, bool) []material.FAQ
	OnQuizMaterial    func(material.Scope) string
}

// HasLectures returns Lectures.
func (r Retrieval) HasLectures(context.Context, material.Scope) bool { return r.Lectures }

// HasFAQs returns FAQs.
func (r Retrieval) HasFAQs(context.Context, material.Scope) bool { return r.FAQs }

// CourseMaterialLanguage returns Language.
func (r Retrieval) CourseMaterialLanguage(context.Context, material.Scope) (string, error) {
	return r.Language, nil
}

// RetrieveLecture calls OnRetrieveLecture.
func (r Retrieval) RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
	return r.OnRetrieveLecture(ctx, scope, query, local)
}

// ContentAt calls OnContentAt.
func (r Retrieval) ContentAt(_ context.Context, scope material.Scope, slides []material.SlidePosition, videos []material.VideoPosition) (material.LectureContent, error) {
	return r.OnContentAt(scope, slides, videos), nil
}

// RetrieveFAQs calls OnRetrieveFAQs.
func (r Retrieval) RetrieveFAQs(_ context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error) {
	return r.OnRetrieveFAQs(scope, query, limit, alpha, local), nil
}

// QuizMaterial calls OnQuizMaterial.
func (r Retrieval) QuizMaterial(_ context.Context, scope material.Scope) (string, error) {
	return r.OnQuizMaterial(scope), nil
}
