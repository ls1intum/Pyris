package search

// This file collects the material for generated quiz questions.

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

// QuizMaterial returns the text of the slides in the scope, up to 50 pieces and
// 40000 characters. It does not search for a topic and needs no model. Only
// content that a student may see is included.
func (s *Service) QuizMaterial(ctx context.Context, scope material.Scope) (string, error) {
	if !scope.Valid() {
		return "", nil
	}
	// A quiz covers the whole lecture, even if the chat belongs to one unit.
	scope.LectureUnitID = nil
	query := vector.Query{
		Filter: s.scopeFilter(vector.Lectures, scope), Properties: material.SlideProperties, Limit: 100,
	}
	cache := unitCache{units: make(map[material.UnitKey]vector.Hit)}
	now := time.Now()
	var content strings.Builder
	const chunkLimit, characterLimit = 50, 40_000
	chunkCount, characterCount := 0, 0
	for query.Offset < maxSearchRows {
		query.Limit = min(100, maxSearchRows-query.Offset)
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
		if err := s.loadUnits(ctx, scope.BaseURL, &cache, material.UnitsOf(scope.BaseURL, owned), nil); err != nil {
			return "", err
		}
		for _, hit := range owned {
			passage, ok := cache.visiblePassage(hit, vector.Lectures, now)
			if !ok {
				continue
			}
			page := 1
			if passage.PageNumber != nil {
				page = *passage.PageNumber
			}
			fragment := fmt.Sprintf("Lecture: %s, Unit: %s, Page %d\n%s\n\n",
				passage.LectureName, passage.LectureUnitName, page, passage.Text)
			fragment = pythontext.Prefix(fragment, characterLimit-characterCount)
			content.WriteString(fragment)
			characterCount += utf8.RuneCountInString(fragment)
			chunkCount++
			if chunkCount == chunkLimit || characterCount == characterLimit {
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
