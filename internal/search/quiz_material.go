package search

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// MCQMaterial fetches released slides directly, without embeddings or reranking.
func (s *Service) MCQMaterial(ctx context.Context, scope material.Scope) (string, error) {
	if !scope.Valid() {
		return "", nil
	}
	scope.LectureUnitID = nil
	query := vector.Query{
		Filter: s.scopeFilter(vector.Lectures, scope), Properties: material.SlideProperties, Limit: 100,
	}
	cache := lectureMetadata{units: make(map[material.UnitKey]vector.Hit)}
	now := time.Now()
	var content strings.Builder
	const chunkLimit, charLimit = 50, 40_000
	count, filled := 0, 0
	for query.Offset < retrievalCeiling {
		query.Limit = min(100, retrievalCeiling-query.Offset)
		hits, err := s.db.Search(ctx, vector.Lectures, query)
		if err != nil {
			return "", err
		}
		owned := hits[:0]
		for _, hit := range hits {
			if scope.Matches(hit.Properties) && material.SlideVisible(hit, now) && material.Text(hit.Properties, "page_text_content") != "" {
				owned = append(owned, hit)
			}
		}
		if err := s.fillLectureMetadata(ctx, scope.BaseURL, &cache, material.UnitsOf(scope.BaseURL, owned), nil); err != nil {
			return "", err
		}
		for _, hit := range owned {
			p, ok := cache.visiblePassage(hit, vector.Lectures, now)
			if !ok {
				continue
			}
			page := 1
			if p.PageNumber != nil {
				page = *p.PageNumber
			}
			fragment := fmt.Sprintf("Lecture: %s, Unit: %s, Page %d\n%s\n\n",
				p.LectureName, p.LectureUnitName, page, p.Text)
			fragment = pythontext.Prefix(fragment, charLimit-filled)
			content.WriteString(fragment)
			filled += utf8.RuneCountInString(fragment)
			count++
			if count == chunkLimit || filled == charLimit {
				return content.String(), nil
			}
		}
		if len(hits) < query.Limit {
			break
		}
		query.Offset += len(hits)
	}
	return content.String(), nil
}
