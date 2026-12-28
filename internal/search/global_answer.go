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
