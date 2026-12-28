package tutor

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/citation"
)

const quizPlaceholder = "[MCQ_RESULT]"

func insertQuiz(answer string, questions []quizQuestion, set bool) string {
	if len(questions) == 0 {
		// A model may echo the placeholder even when no quiz was generated.
		return strings.ReplaceAll(answer, quizPlaceholder, "")
	}
	cleaned := make([]quizQuestion, len(questions))
	for i, q := range questions {
		q.Question = api.Ptr(strings.TrimSpace(citation.StripSourceMarkers(*q.Question)))
		q.Explanation = strings.TrimSpace(citation.StripSourceMarkers(q.Explanation))
		q.Options = append([]quizOption(nil), q.Options...)
		for option := range q.Options {
			q.Options[option].Text = strings.TrimSpace(citation.StripSourceMarkers(q.Options[option].Text))
		}
		q.Source = nil
		cleaned[i] = q
	}
	var widget string
	if len(cleaned) == 1 && !set {
		widget = jsonText(cleaned[0])
	} else {
		// Artemis recognizes a quiz inside an answer by its leading type.
		widget = jsonText(struct {
			Type      string         `json:"type"`
			Questions []quizQuestion `json:"questions"`
		}{"mcq-set", cleaned})
	}
	before, after, found := strings.Cut(answer, quizPlaceholder)
	if found {
		return before + widget + strings.ReplaceAll(after, quizPlaceholder, "")
	}
	return answer + "\n" + widget
}
