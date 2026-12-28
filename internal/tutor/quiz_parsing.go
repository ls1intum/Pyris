package tutor

import (
	"encoding/json"
	"errors"
)

func parseQuizQuestion(text string) (quizQuestion, error) {
	var raw struct {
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
	found := scanJSON(text, func(value json.RawMessage) bool {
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
		parseErr = json.Unmarshal(value, &raw)
		return true
	})
	if parseErr != nil {
		return quizQuestion{}, parseErr
	}
	if !found || (raw.Type != "" && raw.Type != "mcq") || raw.Question == "" || raw.Explanation == "" || len(raw.Options) != 4 {
		return quizQuestion{}, errors.New("invalid or missing MCQ question")
	}
	options := make([]quizOption, len(raw.Options))
	correct := 0
	for i, option := range raw.Options {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(option, &fields); err != nil {
			return quizQuestion{}, errors.New("invalid MCQ option")
		}
		if err := json.Unmarshal(fields["text"], &options[i].Text); err != nil || options[i].Text == "" {
			return quizQuestion{}, errors.New("MCQ option has no text")
		}
		if value, ok := fields["correct"]; ok {
			if err := json.Unmarshal(value, &options[i].Correct); err != nil || string(value) == "null" {
				return quizQuestion{}, errors.New("invalid MCQ correct option")
			}
		}
		if options[i].Correct {
			correct++
		}
	}
	if correct != 1 {
		return quizQuestion{}, errors.New("MCQ must have one correct option")
	}
	return quizQuestion{Type: "mcq", Question: &raw.Question, Options: options, Explanation: raw.Explanation, Source: raw.Source}, nil
}
