package tutor

import (
	"context"

	"github.com/ls1intum/Pyris/internal/search/material"
)

type fakeMaterial struct {
	lectures, faqs bool
	language       string
	lookup         func(context.Context, material.Scope, string, bool) (material.LectureContent, error)
	location       func(material.Scope, []material.SlidePosition, []material.VideoPosition) material.LectureContent
	faq            func(material.Scope, string, int, float64, bool) []material.FAQ
	quiz           func(material.Scope) string
}

func (f fakeMaterial) HasLectures(context.Context, material.Scope) bool { return f.lectures }

func (f fakeMaterial) HasFAQs(context.Context, material.Scope) bool { return f.faqs }

func (f fakeMaterial) CourseMaterialLanguage(context.Context, material.Scope) (string, error) {
	return f.language, nil
}

func (f fakeMaterial) RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
	return f.lookup(ctx, scope, query, local)
}

func (f fakeMaterial) ContextContent(_ context.Context, scope material.Scope, page []material.SlidePosition, timestamp []material.VideoPosition) (material.LectureContent, error) {
	return f.location(scope, page, timestamp), nil
}

func (f fakeMaterial) RetrieveFAQs(_ context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error) {
	return f.faq(scope, query, limit, alpha, local), nil
}

func (f fakeMaterial) MCQMaterial(_ context.Context, scope material.Scope) (string, error) {
	return f.quiz(scope), nil
}
