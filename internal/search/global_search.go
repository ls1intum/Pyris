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

func (s *Service) AnswerGlobalSearch(ctx context.Context, request api.GlobalSearchRequestDTO, reporter callback.Reporter) (callback.Fields, error) {
	included := request.CourseIds
	if api.Value(request.SearchesNothing) {
		included = api.Ptr([]int{})
	}
	policy, err := newVisibilityPolicy(request.Settings.ArtemisBaseUrl, request.AccessContext, included, request.ExcludeCourseIds)
	if err != nil {
		return nil, err
	}
	limit := 5
	if request.Limit != nil {
		limit = *request.Limit
	}
	query := globalQuery{
		text: request.Query, limit: limit, policy: policy,
		local: api.Value(request.Settings.Selection) == "LOCAL_AI",
	}
	usage := make([]llm.Usage, 0)
	navigational := s.intent.Classify(ctx, query.text) == intent.SkipAI
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reportStage := func(name string, names []string) {
		if names == nil {
			names = []string{}
		}
		reporter.Progress(callback.Fields{"stage": name, "stageSources": names})
	}
	if !navigational {
		reporter.Progress(callback.Fields{})
		reportStage("searching", nil)
		query.forAnswer = true
		query.entities = entity.Cards(api.Value(request.EntityCandidates))
		query.onRanking = func() { reportStage("ranking", nil) }
	}
	candidates, err := s.findCandidates(ctx, query)
	if err != nil {
		return nil, searchFailure(ctx, err)
	}
	if navigational {
		return answerFields("", candidates, nil, usage), nil
	}
	if len(candidates) == 0 {
		return answerFields("", nil, nil, usage), nil
	}
	reportStage("found", distinctCourses(candidates))
	reportStage("generating", nil)
	allPointers := true
	for _, found := range candidates {
		if found.entity == nil || !found.entity.ViaPointerTier {
			allPointers = false
			break
		}
	}
	var stream *answerStream
	if api.Value(request.Settings.StreamResponse) {
		stream = &answerStream{reporter: reporter}
	}
	modelText, billed, isCut, err := s.generateAnswer(ctx, query, candidates, allPointers, stream)
	usage = append(usage, billed...)
	if err != nil {
		return callback.Fields{"tokens": usage}, searchFailure(ctx, err)
	}
	if isCut {
		return answerFields("", candidates, nil, usage), nil
	}
	answerSources := candidates
	answerText, used := answer.Parse(modelText, len(answerSources))
	if answerText == "" && stream != nil {
		stream.reset()
	}
	if answerText == "" && !allPointers && !answer.IsRefusal(modelText) {
		entityCandidates := make([]searchCandidate, 0, len(candidates))
		for _, candidate := range candidates {
			if candidate.entity != nil {
				entityCandidates = append(entityCandidates, candidate)
			}
		}
		if len(entityCandidates) > 0 {
			modelText, billed, isCut, err = s.generateAnswer(ctx, query, entityCandidates, true, nil)
			usage = append(usage, billed...)
			if err != nil {
				return callback.Fields{"tokens": usage}, searchFailure(ctx, err)
			}
			if isCut {
				return answerFields("", candidates, nil, usage), nil
			}
			answerSources = entityCandidates
			answerText, used = answer.Parse(modelText, len(answerSources))
		}
	}
	order := answer.ReadingOrder(answerText, used)
	return answerFields(answer.RenumberMarkers(answerText, order), answerSources, order, usage), nil
}

func searchFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return callback.Failure("", "Fatal error.", err)
}

// A nil order returns sources in retrieval order, for navigation or an
// exhausted answer budget. An empty non-nil order returns no cited sources.
func answerFields(answerText string, sources []searchCandidate, order []int, usage []llm.Usage) callback.Fields {
	lectures := make([]api.LectureSearchResultDTO, 0, len(sources))
	entities := make([]entity.Source, 0, len(sources))
	citations := make([]string, 0, len(order))
	appendSource := func(candidate searchCandidate, cited bool) {
		kind := "lecture"
		if candidate.entity != nil {
			kind = "entity"
			entities = append(entities, *candidate.entity)
		} else {
			lectures = append(lectures, *candidate.lecture)
		}
		if cited {
			citations = append(citations, kind)
		}
	}
	if order == nil {
		for _, candidate := range sources {
			appendSource(candidate, false)
		}
	} else {
		for _, index := range order {
			appendSource(sources[index], true)
		}
	}
	var text *string
	if answerText != "" {
		text = &answerText
	}
	return callback.Fields{
		"answer": text, "sources": lectures, "entitySources": entities, "citationSourceTypes": citations, "tokens": usage,
	}
}

func distinctCourses(candidates []searchCandidate) []string {
	names := make([]string, 0)
	seen := make(map[string]bool)
	for _, candidate := range candidates {
		var course *api.CourseInfo
		if candidate.entity != nil {
			course = candidate.entity.Course
		} else {
			course = &candidate.lecture.Course
		}
		if course != nil && !seen[course.Name] {
			seen[course.Name] = true
			names = append(names, course.Name)
		}
	}
	return names
}
