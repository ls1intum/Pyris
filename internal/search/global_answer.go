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

const globalAnswerBilling = "IRIS_GLOBAL_SEARCH_PIPELINE"

const maxAnswerTokens = 16_000

//go:embed prompts/answer.txt
var answerPromptFile string

//go:embed prompts/navigate.txt
var navigatePromptFile string

// The original prompt literals ended on their final word. Keep the text
// byte-identical while letting the source files end in a newline.
var (
	answerPrompt   = strings.TrimSuffix(answerPromptFile, "\n")
	navigatePrompt = strings.TrimSuffix(navigatePromptFile, "\n")
)

func sourceLabel(candidate searchCandidate) string {
	if candidate.entity != nil {
		if course := candidate.entity.Course; course != nil {
			return "[" + course.Name + " — Course information]"
		}
		return "[Course information]"
	}
	lecture := candidate.lecture
	location := fmt.Sprintf("Slide %d", lecture.LectureUnit.PageNumber)
	if lecture.LectureUnit.PageNumber == -1 {
		position := api.Value(lecture.LectureUnit.DisplayMeta)
		if position == "" {
			position = "video"
		}
		location = "Video @ " + position
	}
	return fmt.Sprintf("[%s — %s, %s]", lecture.Course.Name, lecture.Lecture.Name, location)
}

func (s *Service) generateAnswer(ctx context.Context, query globalQuery, candidates []searchCandidate, navigate bool, stream *answerStream) (string, []llm.Usage, bool, error) {
	var content strings.Builder
	for i, candidate := range candidates {
		if i > 0 {
			content.WriteString("\n\n")
		}
		fmt.Fprintf(&content, "[%d] %s\n%s", i+1, sourceLabel(candidate), candidate.snippet())
	}
	role := llm.Role{Pipeline: globalPipeline, Name: "answer", Local: query.local}
	system := answerPrompt
	user := "Course content:\n" + content.String() + "\n\nQuestion: " + query.text +
		"\n\nANSWER LANGUAGE = the language of the question above. The sources' language is irrelevant — translate what you use into the question's language." +
		"\n\nToday is " + query.policy.now.UTC().Format("Monday, 02 January 2006") +
		". When sources from several semesters or course copies conflict, prefer the one most relevant to today and name which course/semester each date belongs to."
	if navigate {
		system = navigatePrompt
		user = "Catalog entries:\n" + content.String() + "\n\nStudent question: " + query.text +
			"\n\nANSWER LANGUAGE = the language of the question above. The entries' language is irrelevant — write your directions in the question's language."
	}
	request := llm.ChatRequest{
		Role: role, MaxTokens: maxAnswerTokens, PipelineID: globalAnswerBilling,
		Messages: []llm.Message{{"role": "system", "content": system}, {"role": "user", "content": user}},
	}
	if stream != nil {
		request.OnDelta = stream.appendText
		request.OnReset = stream.reset
	}
	started := time.Now()
	result, err := s.models.Chat(ctx, request)
	if ctx.Err() != nil {
		return "", result.Usage, false, ctx.Err()
	}
	isCut := errors.Is(err, llm.ErrIncomplete)
	if err == nil && strings.TrimSpace(result.Text) == "" {
		isCut = result.FinishReason == "length"
		if len(result.Usage) > 0 && result.Usage[len(result.Usage)-1].NumOutputTokens >= maxAnswerTokens {
			isCut = true
		}
	}
	if isCut {
		if stream != nil {
			stream.reset()
		}
		slog.WarnContext(ctx, "Global search answer stopped at the emergency output limit", "duration", time.Since(started))
		return "", result.Usage, true, nil
	}
	if err != nil && stream != nil {
		stream.reset()
	}
	slog.InfoContext(ctx, "Global search answer generation", "sources", len(candidates), "duration", time.Since(started), "navigate", navigate)
	return result.Text, result.Usage, false, err
}
