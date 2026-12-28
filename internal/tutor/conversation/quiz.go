package conversation

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

type QuizOption struct {
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

type quizResponse struct {
	QuestionIndex *int `json:"questionIndex"`
	SelectedIndex *int `json:"selectedIndex"`
	Submitted     bool `json:"submitted"`
}

type QuizQuestion struct {
	Type        string        `json:"type,omitempty"`
	Question    *string       `json:"question"`
	Options     []QuizOption  `json:"options"`
	Explanation string        `json:"explanation"`
	Source      *string       `json:"source,omitempty"`
	Response    *quizResponse `json:"response,omitempty"`
}

func describeJSON(raw json.RawMessage) string {
	var widget struct {
		Type string `json:"type"`
		QuizQuestion
		Questions []QuizQuestion `json:"questions"`
		Responses []quizResponse `json:"responses"`
	}
	err := json.Unmarshal(raw, &widget)
	if err == nil && widget.Type == "mcq" && widget.Question != nil {
		return clipQuizDescription("[" + describeQuizQuestion(widget.QuizQuestion, 0, widget.Response) + "]")
	}
	if err == nil && widget.Type == "mcq-set" && len(widget.Questions) > 0 {
		responses := make(map[int]*quizResponse, len(widget.Responses))
		for i := range widget.Responses {
			if index := widget.Responses[i].QuestionIndex; index != nil {
				responses[*index] = &widget.Responses[i]
			}
		}
		questions := make([]string, 0, len(widget.Questions))
		for i, question := range widget.Questions {
			if question.Question == nil {
				break
			}
			response := responses[i]
			if response == nil {
				response = question.Response
			}
			questions = append(questions, describeQuizQuestion(question, i+1, response))
		}
		if len(questions) == len(widget.Questions) {
			return clipQuizDescription("[" + strings.Join(questions, "\n") + "]")
		}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err == nil {
		text := pythontext.Prefix(modeltext.JSON(value), 2000)
		if _, ok := value.(map[string]any); ok {
			return "[Structured content: " + text + "]"
		}
		return text
	}
	return pythontext.Prefix(string(raw), 2000)
}

func clipQuizDescription(text string) string {
	shortened := pythontext.Prefix(text, 12000)
	if len(shortened) != len(text) {
		return shortened + " [...]]"
	}
	return text
}

func describeQuizQuestion(question QuizQuestion, number int, response *quizResponse) string {
	label := "Quiz question"
	if number > 0 {
		label += fmt.Sprint(" ", number)
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%s shown to the student: %s", label, *question.Question)
	for i, option := range question.Options {
		fmt.Fprintf(&text, "\n  %d) %s", i+1, option.Text)
		if option.Correct {
			text.WriteString(" (correct)")
		}
	}
	if question.Explanation != "" {
		fmt.Fprintf(&text, "\n  Explanation: %s", question.Explanation)
	}
	if response != nil && response.Submitted && response.SelectedIndex != nil &&
		*response.SelectedIndex >= 0 && *response.SelectedIndex < len(question.Options) {
		selected := *response.SelectedIndex
		verdict := "incorrect"
		if question.Options[selected].Correct {
			verdict = "correct"
		}
		fmt.Fprintf(&text, "\n  The student answered option %d (%s).", selected+1, verdict)
	} else {
		text.WriteString("\n  The student has not answered it yet.")
	}
	return text.String()
}
