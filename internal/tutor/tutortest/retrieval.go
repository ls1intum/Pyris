package tutortest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/search/material"
)

type Retrieval struct {
	Lectures          bool
	FAQs              bool
	Language          string
	OnRetrieveLecture func(context.Context, material.Scope, string, bool) (material.LectureContent, error)
	OnContentAt       func(material.Scope, []material.SlidePosition, []material.VideoPosition) material.LectureContent
	OnRetrieveFAQs    func(material.Scope, string, int, float64, bool) []material.FAQ
	OnQuizMaterial    func(material.Scope) string
}

func (r Retrieval) HasLectures(context.Context, material.Scope) bool { return r.Lectures }

func (r Retrieval) HasFAQs(context.Context, material.Scope) bool { return r.FAQs }

func (r Retrieval) CourseMaterialLanguage(context.Context, material.Scope) (string, error) {
	return r.Language, nil
}

func (r Retrieval) RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
	return r.OnRetrieveLecture(ctx, scope, query, local)
}

func (r Retrieval) ContentAt(_ context.Context, scope material.Scope, slides []material.SlidePosition, videos []material.VideoPosition) (material.LectureContent, error) {
	return r.OnContentAt(scope, slides, videos), nil
}

func (r Retrieval) RetrieveFAQs(_ context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error) {
	return r.OnRetrieveFAQs(scope, query, limit, alpha, local), nil
}

func (r Retrieval) QuizMaterial(_ context.Context, scope material.Scope) (string, error) {
	return r.OnQuizMaterial(scope), nil
}
