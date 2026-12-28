package tutortest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/search/material"
)

type Retrieval struct {
	Lectures, FAQs    bool
	Language          string
	OnRetrieveLecture func(context.Context, material.Scope, string, bool) (material.LectureContent, error)
	OnContextContent  func(material.Scope, []material.SlidePosition, []material.VideoPosition) material.LectureContent
	OnRetrieveFAQs    func(material.Scope, string, int, float64, bool) []material.FAQ
	OnMCQMaterial     func(material.Scope) string
}

func (f Retrieval) HasLectures(context.Context, material.Scope) bool { return f.Lectures }

func (f Retrieval) HasFAQs(context.Context, material.Scope) bool { return f.FAQs }

func (f Retrieval) CourseMaterialLanguage(context.Context, material.Scope) (string, error) {
	return f.Language, nil
}

func (f Retrieval) RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
	return f.OnRetrieveLecture(ctx, scope, query, local)
}

func (f Retrieval) ContextContent(_ context.Context, scope material.Scope, page []material.SlidePosition, timestamp []material.VideoPosition) (material.LectureContent, error) {
	return f.OnContextContent(scope, page, timestamp), nil
}

func (f Retrieval) RetrieveFAQs(_ context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error) {
	return f.OnRetrieveFAQs(scope, query, limit, alpha, local), nil
}

func (f Retrieval) MCQMaterial(_ context.Context, scope material.Scope) (string, error) {
	return f.OnMCQMaterial(scope), nil
}
