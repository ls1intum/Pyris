package quiz

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

const Placeholder = "[MCQ_RESULT]"

func Insert(answer string, questions []conversation.QuizQuestion, set bool) string {
	if len(questions) == 0 {
		// A model may echo the placeholder even when no quiz was generated.
		return strings.ReplaceAll(answer, Placeholder, "")
	}
	cleaned := make([]conversation.QuizQuestion, len(questions))
	for i, q := range questions {
		q.Question = api.Ptr(strings.TrimSpace(citation.StripSourceMarkers(*q.Question)))
		q.Explanation = strings.TrimSpace(citation.StripSourceMarkers(q.Explanation))
		q.Options = append([]conversation.QuizOption(nil), q.Options...)
		for option := range q.Options {
			q.Options[option].Text = strings.TrimSpace(citation.StripSourceMarkers(q.Options[option].Text))
		}
		q.Source = nil
		cleaned[i] = q
	}
	var widget string
	if len(cleaned) == 1 && !set {
		widget = modeltext.JSON(cleaned[0])
	} else {
		// Artemis recognizes a quiz inside an answer by its leading type.
		widget = modeltext.JSON(struct {
			Type      string                      `json:"type"`
			Questions []conversation.QuizQuestion `json:"questions"`
		}{"mcq-set", cleaned})
	}
	before, after, found := strings.Cut(answer, Placeholder)
	if found {
		return before + widget + strings.ReplaceAll(after, Placeholder, "")
	}
	return answer + "\n" + widget
}
