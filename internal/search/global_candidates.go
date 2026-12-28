package search

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/cases"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/search/entity"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	globalPipeline = "global_search_pipeline"
	maxEntityCards = 25
)

var caseFolder = cases.Fold()

type globalQuery struct {
	text      string
	limit     int
	local     bool
	forAnswer bool
	policy    visibilityPolicy
	entities  []entity.Source
	onRanking func()
}

type searchCandidate struct {
	score   float64
	unit    material.UnitKey
	lecture *api.LectureSearchResultDTO
	entity  *entity.Source
}

func (c searchCandidate) snippet() string {
	if c.entity != nil {
		return c.entity.Snippet
	}
	return c.lecture.Snippet
}

func (s *Service) SearchLectures(ctx context.Context, request api.LectureSearchRequestDTO) ([]api.LectureSearchResultDTO, error) {
	policy, err := newVisibilityPolicy(request.ArtemisBaseUrl, request.AccessContext, request.CourseIds, request.ExcludeCourseIds)
	if err != nil {
		return nil, err
	}
	query := globalQuery{text: request.Query, limit: 10, policy: policy, local: api.Value(request.Selection) == api.LOCALAI}
	if request.Limit != nil {
		query.limit = *request.Limit
	}
	candidates, err := s.findCandidates(ctx, query)
	if err != nil {
		return nil, err
	}
	result := make([]api.LectureSearchResultDTO, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.lecture != nil {
			result = append(result, *candidate.lecture)
		}
	}
	return result, nil
}

func (s *Service) findCandidates(ctx context.Context, query globalQuery) ([]searchCandidate, error) {
	if query.policy.permitsNoCourse() && len(query.entities) == 0 {
		return nil, nil
	}
	keywordOnly := query.local && s.cfg.LocalGlobalSearchUsesKeywordsOnly()
	var embedding []float32
	if !query.policy.permitsNoCourse() && !keywordOnly {
		var err error
		embedding, err = s.embedQuery(ctx, llm.Role{Pipeline: globalPipeline, Name: "embedding", Local: query.local}, query.text, true)
		if err != nil {
			return nil, err
		}
	}
	vectorWeights := []float64{.75}
	if keywordOnly {
		vectorWeights = []float64{0}
	} else if query.forAnswer {
		vectorWeights = []float64{.5, .1}
	}
	entities := entity.DropSemesterTwins(query.entities, query.text)
	entities = entities[:min(len(entities), maxEntityCards)]
	entityCandidates := make([]searchCandidate, len(entities))
	for i := range entities {
		entityCandidates[i] = searchCandidate{entity: &entities[i]}
	}
	for _, vectorWeight := range vectorWeights {
		start := time.Now()
		var recalled []searchCandidate
		if !query.policy.permitsNoCourse() {
			var err error
			recalled, err = s.findVisibleCandidates(ctx, query, vector.Hybrid{Query: query.text, Vector: embedding, Alpha: vectorWeight})
			if err != nil {
				return nil, err
			}
		}
		if query.onRanking != nil {
			query.onRanking()
		}
		selected := s.rankCandidates(ctx, query, recalled, entityCandidates)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if query.forAnswer && s.cfg.GlobalSearchExpandUnits {
			var err error
			selected, err = s.expandUnits(ctx, query.policy, selected)
			if err != nil {
				return nil, err
			}
		}
		slog.InfoContext(ctx, "Global search retrieval", "recall", len(recalled), "entities", len(entityCandidates), "selected", len(selected), "duration", time.Since(start), "alpha", vectorWeight)
		if len(selected) > 0 {
			return selected, nil
		}
	}
	return nil, nil
}

func sortCandidates(candidates []searchCandidate) {
	slices.SortStableFunc(candidates, func(a, b searchCandidate) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
}

func snippetKey(candidate searchCandidate) string {
	return strings.TrimSpace(caseFolder.String(pythontext.Prefix(candidate.snippet(), 100)))
}

func dropDuplicateSnippets(candidates []searchCandidate) []searchCandidate {
	seen := make(map[string]bool, len(candidates))
	distinct := candidates[:0]
	for _, candidate := range candidates {
		key := snippetKey(candidate)
		if !seen[key] {
			seen[key] = true
			distinct = append(distinct, candidate)
		}
	}
	return distinct
}
