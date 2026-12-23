package search

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/intent"
	"github.com/ls1intum/Pyris/internal/llm"
)

const globalBillingPipeline = "IRIS_GLOBAL_SEARCH_PIPELINE"
const globalAnswerBudget = 16_000

//go:embed prompts/answer.txt
var answerFile string

//go:embed prompts/navigate.txt
var navigateFile string

// The original prompt literals ended on their final word. Keep the text
// byte-identical while letting the source files end in a newline.
var (
	answerPrompt   = strings.TrimSuffix(answerFile, "\n")
	navigatePrompt = strings.TrimSuffix(navigateFile, "\n")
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
		q.entities = renderEntities(api.Value(dto.EntityCandidates))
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
		if hit.entity == nil || !hit.entity.viaPointerTier {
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
	answer, used := parseAnswer(raw, len(contextHits))
	if answer == "" && stream != nil {
		stream.reset()
	}
	if answer == "" && !allPointers && !deliberateRefusal(raw) {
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
			answer, used = parseAnswer(raw, len(contextHits))
		}
	}
	order := readingOrder(answer, used)
	return globalFields(renumberMarkers(answer, order), contextHits, order, usage), nil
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
	entities := make([]entitySource, 0, len(context))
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

func sourceLabel(hit searchCandidate) string {
	if hit.entity != nil {
		if course := hit.entity.Course; course != nil {
			return "[" + course.Name + " — Course information]"
		}
		return "[Course information]"
	}
	lecture := hit.lecture
	location := fmt.Sprintf("Slide %d", lecture.LectureUnit.PageNumber)
	if lecture.LectureUnit.PageNumber == -1 {
		meta := api.Value(lecture.LectureUnit.DisplayMeta)
		if meta == "" {
			meta = "video"
		}
		location = "Video @ " + meta
	}
	return fmt.Sprintf("[%s — %s, %s]", lecture.Course.Name, lecture.Lecture.Name, location)
}

func (s *Service) generateAnswer(ctx context.Context, q globalQuery, hits []searchCandidate, navigate bool, stream *answerStream) (string, []llm.Usage, bool, error) {
	var content strings.Builder
	for i, hit := range hits {
		if i > 0 {
			content.WriteString("\n\n")
		}
		fmt.Fprintf(&content, "[%d] %s\n%s", i+1, sourceLabel(hit), hit.snippet())
	}
	role := llm.Role{Pipeline: globalPipeline, Name: "answer", Local: q.local}
	system := answerPrompt
	user := "Course content:\n" + content.String() + "\n\nQuestion: " + q.query +
		"\n\nANSWER LANGUAGE = the language of the question above. The sources' language is irrelevant — translate what you use into the question's language." +
		"\n\nToday is " + q.policy.now.UTC().Format("Monday, 02 January 2006") +
		". When sources from several semesters or course copies conflict, prefer the one most relevant to today and name which course/semester each date belongs to."
	if navigate {
		system = navigatePrompt
		user = "Catalog entries:\n" + content.String() + "\n\nStudent question: " + q.query +
			"\n\nANSWER LANGUAGE = the language of the question above. The entries' language is irrelevant — write your directions in the question's language."
	}
	request := llm.ChatRequest{
		Role: role, MaxTokens: globalAnswerBudget, PipelineID: globalBillingPipeline,
		Messages: []llm.Message{{"role": "system", "content": system}, {"role": "user", "content": user}},
	}
	if stream != nil {
		request.OnDelta = stream.delta
		request.OnReset = stream.reset
	}
	started := time.Now()
	result, err := s.models.Chat(ctx, request)
	if ctx.Err() != nil {
		return "", result.Usage, false, ctx.Err()
	}
	cut := errors.Is(err, llm.ErrIncomplete)
	if err == nil && strings.TrimSpace(result.Text) == "" {
		cut = result.FinishReason == "length"
		if len(result.Usage) > 0 && result.Usage[len(result.Usage)-1].NumOutputTokens >= globalAnswerBudget {
			cut = true
		}
	}
	if cut {
		if stream != nil {
			stream.reset()
		}
		slog.WarnContext(ctx, "Global search answer stopped at the emergency output limit", "duration", time.Since(started))
		return "", result.Usage, true, nil
	}
	if err != nil && stream != nil {
		stream.reset()
	}
	slog.InfoContext(ctx, "Global search answer generation", "sources", len(hits), "duration", time.Since(started), "navigate", navigate)
	return result.Text, result.Usage, false, err
}

type answerStream struct {
	downstream callback.Reporter
	buffer     string
	started    bool
	refused    bool
}

func (s *answerStream) delta(delta string) {
	if s.refused {
		return
	}
	if s.started {
		s.downstream.Delta(delta, nil)
		return
	}
	s.buffer += delta
	text := strings.ToLower(strings.TrimSpace(s.buffer))
	if strings.HasPrefix(text, noAnswer) {
		s.refused = true
		s.buffer = ""
		return
	}
	if strings.HasPrefix(noAnswer, text) {
		return
	}
	s.downstream.Delta(s.buffer, nil)
	s.buffer = ""
	s.started = true
}

func (s *answerStream) reset() {
	if s.started {
		s.downstream.ResetDelta()
	}
	s.buffer = ""
	s.started = false
	s.refused = false
}
