package search

// This file is the center of the global search: it connects finding, ranking
// and expanding.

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

// Values for the whole global search. Other limits are next to the steps that
// use them.
const (
	// globalPipeline is the name of the pipeline in llm_configuration.
	globalPipeline = "global_search_pipeline"
	// maxEntityCards is the number of entities from Artemis that take part in
	// the ranking.
	maxEntityCards = 25
)

// caseFolder removes the difference between large and small letters in all
// scripts.
var caseFolder = cases.Fold()

// globalQuery is a global search after its request has been read.
type globalQuery struct {
	text string
	// limit is the number of results. An answer can have a few more sources.
	limit int
	// local is true if only local models may be used.
	local bool
	// forAnswer is true if the results are the sources of an answer. The search
	// then takes more time for better results.
	forAnswer bool
	policy    visibilityPolicy
	// entities is the course information from Artemis. It is only used for an
	// answer.
	entities []entity.Source
	// onRanking is called before the reranker starts. It can be nil.
	onRanking func()
}

// searchCandidate is a possible result: either a passage of a lecture or an
// entity.
type searchCandidate struct {
	// score is comparable only between candidates of the same step. It comes
	// from the database first and from the reranker later.
	score float64
	// unit is the lecture unit of a passage. It is empty for an entity.
	unit material.UnitKey
	// lecture is nil for an entity.
	lecture *api.LectureSearchResultDTO
	// entity is nil for a passage.
	entity *entity.Source
}

// snippet returns the text of the candidate.
func (c searchCandidate) snippet() string {
	if c.entity != nil {
		return c.entity.Snippet
	}
	return c.lecture.Snippet
}

// SearchLectures returns the passages that fit a question, best first, without
// an answer. The default number of results is 10. It implements the plain
// result list in the search field.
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

// findCandidates returns the results for a query in the final order. If there
// are none, the result is empty and no error.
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
	// If the search for an answer finds nothing, it is repeated with almost only
	// keywords. This finds names that the embedding does not know.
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

// sortCandidates sorts by score, best first. Candidates with the same score
// keep their order.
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

// snippetKey returns the beginning of the text in a form that is equal for
// copies.
func snippetKey(candidate searchCandidate) string {
	return strings.TrimSpace(caseFolder.String(pythontext.Prefix(candidate.snippet(), 100)))
}

// dropDuplicateSnippets keeps the first of several candidates with the same
// text. The same slides are often used in several courses.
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
