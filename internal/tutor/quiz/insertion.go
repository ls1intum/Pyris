package quiz

// This file puts the questions into the answer.

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

// Placeholder is the word that the chat model writes where the quiz belongs. It
// must not reach the student.
const Placeholder = "[MCQ_RESULT]"

// Insert returns the answer with the questions as JSON, where Artemis finds and
// shows them. If the model has forgotten the placeholder, they come at the end.
// Without questions, only the placeholder is removed.
//
// asSet is true if the student asked for several questions. They are shown as a
// set even if only one could be generated.
func Insert(answer string, questions []conversation.QuizQuestion, asSet bool) string {
	if len(questions) == 0 {
		// A model may echo the placeholder even when no quiz was generated.
		return strings.ReplaceAll(answer, Placeholder, "")
	}
	cleaned := make([]conversation.QuizQuestion, len(questions))
	for i, question := range questions {
		question.Question = api.Ptr(strings.TrimSpace(citation.StripSourceMarkers(*question.Question)))
		question.Explanation = strings.TrimSpace(citation.StripSourceMarkers(question.Explanation))
		question.Options = append([]conversation.QuizOption(nil), question.Options...)
		for option := range question.Options {
			question.Options[option].Text = strings.TrimSpace(citation.StripSourceMarkers(question.Options[option].Text))
		}
		question.Source = nil
		cleaned[i] = question
	}
	var widget string
	if len(cleaned) == 1 && !asSet {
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
