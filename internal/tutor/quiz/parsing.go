package quiz

// This file reads a question from the answer of a model.

import (
	"encoding/json"
	"errors"

	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

// parseQuestion returns the first question in text. It must have an explanation
// and four options, one of which is right.
func parseQuestion(text string) (conversation.QuizQuestion, error) {
	var candidate struct {
		Type        string            `json:"type"`
		Question    string            `json:"question"`
		Explanation string            `json:"explanation"`
		Options     []json.RawMessage `json:"options"`
		Source      *string           `json:"source"`
	}
	isQuestion := func(value json.RawMessage) bool {
		var fields map[string]json.RawMessage
		if json.Unmarshal(value, &fields) != nil {
			return false
		}
		_, hasQuestion := fields["question"]
		return hasQuestion
	}
	var parseErr error
	found := modeltext.ScanJSON(text, func(value json.RawMessage) bool {
		// Models sometimes return a list or a set with one question.
		if value[0] == '[' {
			var values []json.RawMessage
			if json.Unmarshal(value, &values) != nil || len(values) == 0 {
				return false
			}
			for _, element := range values {
				if !isQuestion(element) {
					return false
				}
			}
			value = values[0]
		} else {
			var set struct {
				Type      string
				Questions []json.RawMessage
			}
			_ = json.Unmarshal(value, &set)
			if set.Type == "mcq-set" {
				if len(set.Questions) == 0 {
					parseErr = errors.New("response contained no MCQ question")
					return true
				}
				value = set.Questions[0]
			} else if !isQuestion(value) {
				return false
			}
		}
		parseErr = json.Unmarshal(value, &candidate)
		return true
	})
	if parseErr != nil {
		return conversation.QuizQuestion{}, parseErr
	}
	if !found || (candidate.Type != "" && candidate.Type != "mcq") || candidate.Question == "" || candidate.Explanation == "" || len(candidate.Options) != 4 {
		return conversation.QuizQuestion{}, errors.New("invalid or missing MCQ question")
	}
	options := make([]conversation.QuizOption, len(candidate.Options))
	correct := 0
	for i, option := range candidate.Options {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(option, &fields); err != nil {
			return conversation.QuizQuestion{}, errors.New("invalid MCQ option")
		}
		if err := json.Unmarshal(fields["text"], &options[i].Text); err != nil || options[i].Text == "" {
			return conversation.QuizQuestion{}, errors.New("MCQ option has no text")
		}
		if value, ok := fields["correct"]; ok {
			if err := json.Unmarshal(value, &options[i].Correct); err != nil || string(value) == "null" {
				return conversation.QuizQuestion{}, errors.New("invalid MCQ correct option")
			}
		}
		if options[i].Correct {
			correct++
		}
	}
	if correct != 1 {
		return conversation.QuizQuestion{}, errors.New("MCQ must have one correct option")
	}
	return conversation.QuizQuestion{Type: "mcq", Question: &candidate.Question, Options: options, Explanation: candidate.Explanation, Source: candidate.Source}, nil
}
