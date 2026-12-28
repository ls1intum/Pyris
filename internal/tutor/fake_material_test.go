package tutor

import (
	"context"

	"github.com/ls1intum/Pyris/internal/search"
)

type fakeMaterial struct {
	lectures, faqs bool
	language       string
	lookup         func(context.Context, search.Scope, string, bool) (search.LectureContent, error)
	location       func(search.Scope, []search.ContextPage, []search.ContextTimestamp) search.LectureContent
	faq            func(search.Scope, string, int, float64, bool) []search.FAQ
	quiz           func(search.Scope) string
}

func (f fakeMaterial) HasLectures(context.Context, search.Scope) bool { return f.lectures }

func (f fakeMaterial) HasFAQs(context.Context, search.Scope) bool { return f.faqs }

func (f fakeMaterial) CourseMaterialLanguage(context.Context, search.Scope) (string, error) {
	return f.language, nil
}

func (f fakeMaterial) RetrieveLecture(ctx context.Context, scope search.Scope, query string, local bool) (search.LectureContent, error) {
	return f.lookup(ctx, scope, query, local)
}

func (f fakeMaterial) ContextContent(_ context.Context, scope search.Scope, page []search.ContextPage, timestamp []search.ContextTimestamp) (search.LectureContent, error) {
	return f.location(scope, page, timestamp), nil
}

func (f fakeMaterial) RetrieveFAQs(_ context.Context, scope search.Scope, query string, limit int, alpha float64, local bool) ([]search.FAQ, error) {
	return f.faq(scope, query, limit, alpha, local), nil
}

func (f fakeMaterial) MCQMaterial(_ context.Context, scope search.Scope) (string, error) {
	return f.quiz(scope), nil
}
