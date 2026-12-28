package search

import (
	"context"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) HasLectures(ctx context.Context, scope material.Scope) bool {
	hit, err := s.firstOwned(ctx, vector.LectureUnits, scope, material.UnitKeyProperties, nil)
	if err != nil {
		slog.WarnContext(ctx, "Lecture lookup failed; continuing without lecture retrieval", "error", err)
		return false
	}
	return hit != nil
}

func (s *Service) CourseMaterialLanguage(ctx context.Context, scope material.Scope) (string, error) {
	hit, err := s.firstOwned(ctx, vector.LectureUnits, scope, append([]string{"course_language"}, material.UnitKeyProperties...), nil)
	if err != nil || hit == nil {
		return "", err
	}
	return material.Text(hit.Properties, "course_language"), nil
}

func (s *Service) firstOwned(ctx context.Context, collection string, scope material.Scope, properties []string, accept func(vector.Hit) bool) (*vector.Hit, error) {
	if !scope.Valid() {
		return nil, nil
	}
	query := vector.Query{Filter: s.scopeFilter(collection, scope), Properties: properties, Limit: 1}
	for query.Offset < retrievalCeiling {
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
		query.Limit = min(100, retrievalCeiling-query.Offset)
	}
	return nil, nil
}
