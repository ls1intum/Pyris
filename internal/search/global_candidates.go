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
	entityMax      = 25
)

var foldSnippet = cases.Fold()

type globalQuery struct {
	query            string
	limit            int
	local, forAnswer bool
	policy           visibilityPolicy
	entities         []entity.Source
	onRanking        func()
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

func (s *Service) Lectures(ctx context.Context, dto api.LectureSearchRequestDTO) ([]api.LectureSearchResultDTO, error) {
	policy, err := newVisibility(dto.ArtemisBaseUrl, dto.AccessContext, dto.CourseIds, dto.ExcludeCourseIds)
	if err != nil {
		return nil, err
	}
	query := globalQuery{query: dto.Query, limit: 10, policy: policy, local: api.Value(dto.Selection) == api.LOCALAI}
	if dto.Limit != nil {
		query.limit = *dto.Limit
	}
	hits, err := s.globalCandidates(ctx, query)
	if err != nil {
		return nil, err
	}
	result := make([]api.LectureSearchResultDTO, 0, len(hits))
	for _, hit := range hits {
		if hit.lecture != nil {
			result = append(result, *hit.lecture)
		}
	}
	return result, nil
}

func (s *Service) globalCandidates(ctx context.Context, q globalQuery) ([]searchCandidate, error) {
	if q.policy.noCourses() && len(q.entities) == 0 {
		return nil, nil
	}
	keywordOnly := q.local && s.cfg.LocalGlobalKeywordOnly()
	var embedding []float32
	if !q.policy.noCourses() && !keywordOnly {
		var err error
		embedding, err = s.embedQuery(ctx, llm.Role{Pipeline: globalPipeline, Name: "embedding", Local: q.local}, q.query, true)
		if err != nil {
			return nil, err
		}
	}
	alphas := []float64{.75}
	if keywordOnly {
		alphas = []float64{0}
	} else if q.forAnswer {
		alphas = []float64{.5, .1}
	}
	entities := entity.DropSemesterTwins(q.entities, q.query)
	entities = entities[:min(len(entities), entityMax)]
	entityPool := make([]searchCandidate, len(entities))
	for i := range entities {
		entityPool[i] = searchCandidate{entity: &entities[i]}
	}
	for _, alpha := range alphas {
		start := time.Now()
		var recalled []searchCandidate
		if !q.policy.noCourses() {
			var err error
			recalled, err = s.recallVisible(ctx, q, vector.Hybrid{Query: q.query, Vector: embedding, Alpha: alpha})
			if err != nil {
				return nil, err
			}
		}
		if q.onRanking != nil {
			q.onRanking()
		}
		selected := s.rankGlobal(ctx, q, recalled, entityPool)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if q.forAnswer && s.cfg.GlobalSearchExpandUnits {
			var err error
			selected, err = s.expandGlobal(ctx, q.policy, selected)
			if err != nil {
				return nil, err
			}
		}
		slog.InfoContext(ctx, "Global search retrieval", "recall", len(recalled), "entities", len(entityPool), "selected", len(selected), "duration", time.Since(start), "alpha", alpha)
		if len(selected) > 0 {
			return selected, nil
		}
	}
	return nil, nil
}

func sortCandidates(items []searchCandidate) {
	slices.SortStableFunc(items, func(a, b searchCandidate) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
}

func snippetKey(c searchCandidate) string {
	return strings.TrimSpace(foldSnippet.String(pythontext.Prefix(c.snippet(), 100)))
}

func dedupeSnippets(scored []searchCandidate) []searchCandidate {
	seen := make(map[string]bool, len(scored))
	deduped := scored[:0]
	for _, candidate := range scored {
		key := snippetKey(candidate)
		if !seen[key] {
			seen[key] = true
			deduped = append(deduped, candidate)
		}
	}
	return deduped
}
