package search

// This file lets a model answer a global search from its sources.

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

// globalAnswerBilling is the name under which Artemis books the cost.
const globalAnswerBilling = "IRIS_GLOBAL_SEARCH_PIPELINE"

// maxAnswerTokens only stops a model that does not end. The prompt asks for a
// much shorter answer.
const maxAnswerTokens = 16_000

// answerPromptFile is the prompt for an answer from sources.
//
//go:embed prompts/answer.txt
var answerPromptFile string

// navigatePromptFile is the prompt for a hint where the user can look.
//
//go:embed prompts/navigate.txt
var navigatePromptFile string

// The prompts as they are sent. They do not end with a line feed, but the files
// do.
var (
	// answerPrompt is the content of [answerPromptFile].
	answerPrompt = strings.TrimSuffix(answerPromptFile, "\n")
	// navigatePrompt is the content of [navigatePromptFile].
	navigatePrompt = strings.TrimSuffix(navigatePromptFile, "\n")
)

// sourceLabel returns the heading of a source in the prompt: the course, and
// the slide or the time in the video.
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

// generateAnswer asks the model and returns its text, the usage and whether the
// output limit was reached.
//
// candidates are the sources. If navigate is true, the model only says where
// the user can look. The draft goes to stream unless it is nil. The usage is
// also valid with an error and has to be reported.
//
// A cut answer is no error. It is not shown, because its end is missing, and
// the caller returns only the sources.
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
	// A model can use up the whole limit with reasoning. Not every provider
	// says so in the finish reason.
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
