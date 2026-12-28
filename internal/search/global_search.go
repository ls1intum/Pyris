package search

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/answer"
	"github.com/ls1intum/Pyris/internal/search/entity"
	"github.com/ls1intum/Pyris/internal/search/intent"
)

func (s *Service) Global(ctx context.Context, dto api.GlobalSearchRequestDTO, reporter callback.Reporter) (callback.Fields, error) {
	included := dto.CourseIds
	if api.Value(dto.SearchesNothing) {
		included = api.Ptr([]int{})
	}
	policy, err := newVisibility(dto.Settings.ArtemisBaseUrl, dto.AccessContext, included, dto.ExcludeCourseIds)
	if err != nil {
		return nil, err
	}
	limit := 5
	if dto.Limit != nil {
		limit = *dto.Limit
	}
	q := globalQuery{
		query: dto.Query, limit: limit, policy: policy,
		local: api.Value(dto.Settings.Selection) == "LOCAL_AI",
	}
	usage := make([]llm.Usage, 0)
	navigational := s.intent.Classify(ctx, q.query) == intent.SkipAI
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stage := func(name string, names []string) {
		if names == nil {
			names = []string{}
		}
		reporter.Progress(callback.Fields{"stage": name, "stageSources": names})
	}
	if !navigational {
		reporter.Progress(callback.Fields{})
		stage("searching", nil)
		q.forAnswer = true
		q.entities = entity.Cards(api.Value(dto.EntityCandidates))
		q.onRanking = func() { stage("ranking", nil) }
	}
	hits, err := s.globalCandidates(ctx, q)
	if err != nil {
		return nil, globalFailure(ctx, err)
	}
	if navigational {
		return globalFields("", hits, nil, usage), nil
	}
	if len(hits) == 0 {
		return globalFields("", nil, nil, usage), nil
	}
	stage("found", distinctCourses(hits))
	stage("generating", nil)
	allPointers := true
	for _, hit := range hits {
		if hit.entity == nil || !hit.entity.ViaPointerTier {
			allPointers = false
			break
		}
	}
	var stream *answerStream
	if api.Value(dto.Settings.StreamResponse) {
		stream = &answerStream{downstream: reporter}
	}
	raw, billed, cut, err := s.generateAnswer(ctx, q, hits, allPointers, stream)
	usage = append(usage, billed...)
	if err != nil {
		return callback.Fields{"tokens": usage}, globalFailure(ctx, err)
	}
	if cut {
		return globalFields("", hits, nil, usage), nil
	}
	contextHits := hits
	answerText, used := answer.Parse(raw, len(contextHits))
	if answerText == "" && stream != nil {
		stream.reset()
	}
	if answerText == "" && !allPointers && !answer.IsRefusal(raw) {
		entityHits := make([]searchCandidate, 0, len(hits))
		for _, candidate := range hits {
			if candidate.entity != nil {
				entityHits = append(entityHits, candidate)
			}
		}
		if len(entityHits) > 0 {
			raw, billed, cut, err = s.generateAnswer(ctx, q, entityHits, true, nil)
			usage = append(usage, billed...)
			if err != nil {
				return callback.Fields{"tokens": usage}, globalFailure(ctx, err)
			}
			if cut {
				return globalFields("", hits, nil, usage), nil
			}
			contextHits = entityHits
			answerText, used = answer.Parse(raw, len(contextHits))
		}
	}
	order := answer.ReadingOrder(answerText, used)
	return globalFields(answer.RenumberMarkers(answerText, order), contextHits, order, usage), nil
}

func globalFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return callback.Failure("", "Fatal error.", err)
}

// A nil order returns sources in retrieval order, for navigation or an
// exhausted answer budget. An empty non-nil order returns no cited sources.
func globalFields(answer string, context []searchCandidate, order []int, usage []llm.Usage) callback.Fields {
	lectures := make([]api.LectureSearchResultDTO, 0, len(context))
	entities := make([]entity.Source, 0, len(context))
	citations := make([]string, 0, len(order))
	appendSource := func(candidate searchCandidate, cited bool) {
		citationKind := "lecture"
		if candidate.entity != nil {
			citationKind = "entity"
			entities = append(entities, *candidate.entity)
		} else {
			lectures = append(lectures, *candidate.lecture)
		}
		if cited {
			citations = append(citations, citationKind)
		}
	}
	if order == nil {
		for _, candidate := range context {
			appendSource(candidate, false)
		}
	} else {
		for _, index := range order {
			appendSource(context[index], true)
		}
	}
	var text *string
	if answer != "" {
		text = &answer
	}
	return callback.Fields{
		"answer": text, "sources": lectures, "entitySources": entities, "citationSourceTypes": citations, "tokens": usage,
	}
}

func distinctCourses(hits []searchCandidate) []string {
	names := make([]string, 0)
	seen := make(map[string]bool)
	for _, hit := range hits {
		var course *api.CourseInfo
		if hit.entity != nil {
			course = hit.entity.Course
		} else {
			course = &hit.lecture.Course
		}
		if course != nil && !seen[course.Name] {
			seen[course.Name] = true
			names = append(names, course.Name)
		}
	}
	return names
}
