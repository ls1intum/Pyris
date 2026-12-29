package search

// This file answers simple questions about the lectures of a course.

import (
	"context"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// HasLectures reports whether a course has indexed lectures. The chat offers
// the search as a tool only then. A failure counts as "no", because the chat
// can answer without lectures.
func (s *Service) HasLectures(ctx context.Context, scope material.Scope) bool {
	hit, err := s.firstRow(ctx, vector.LectureUnits, scope, material.UnitKeyProperties, nil)
	if err != nil {
		slog.WarnContext(ctx, "Lecture lookup failed; continuing without lecture retrieval", "error", err)
		return false
	}
	return hit != nil
}

// CourseMaterialLanguage returns the language of the lectures as a code, or an
// empty string if it is unknown. It is taken from the first unit that is found.
func (s *Service) CourseMaterialLanguage(ctx context.Context, scope material.Scope) (string, error) {
	hit, err := s.firstRow(ctx, vector.LectureUnits, scope, append([]string{"course_language"}, material.UnitKeyProperties...), nil)
	if err != nil || hit == nil {
		return "", err
	}
	return material.Text(hit.Properties, "course_language"), nil
}

// firstRow returns the first row in the scope that accept accepts, or nil.
// accept can be nil. It reads one row first, which is enough in most cases, and
// then larger pages.
func (s *Service) firstRow(ctx context.Context, collection string, scope material.Scope, properties []string, accept func(vector.Hit) bool) (*vector.Hit, error) {
	if !scope.Valid() {
		return nil, nil
	}
	query := vector.Query{Filter: s.scopeFilter(collection, scope), Properties: properties, Limit: 1}
	for query.Offset < maxSearchRows {
		hits, err := s.db.Search(ctx, collection, query)
		if err != nil {
			return nil, err
		}
		for _, hit := range hits {
			if scope.Matches(hit.Properties) && (accept == nil || accept(hit)) {
				return &hit, nil
			}
		}
		if len(hits) < query.Limit {
			break
		}
		query.Offset += len(hits)
		query.Limit = min(100, maxSearchRows-query.Offset)
	}
	return nil, nil
}
