package tutor

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

const recentHistoryLimit = 15

type storedContent struct {
	Text     *string
	JSON     json.RawMessage
	Image    string
	ToolText *string
}

func readContent(content api.PyrisMessage_Contents_Item) storedContent {
	raw, _ := content.MarshalJSON()
	var wire struct {
		Text     *string         `json:"textContent"`
		JSON     json.RawMessage `json:"jsonContent"`
		Image    string          `json:"pdfFile"`
		ToolText *string         `json:"toolContent"`
	}
	_ = json.Unmarshal(raw, &wire)
	if len(wire.JSON) > 0 && wire.JSON[0] == '"' {
		// Older Artemis versions sent structured content in a JSON string.
		var encoded string
		if err := json.Unmarshal(wire.JSON, &encoded); err == nil && json.Valid([]byte(encoded)) {
			wire.JSON = json.RawMessage(encoded)
		}
	}
	return storedContent{wire.Text, wire.JSON, wire.Image, wire.ToolText}
}

func firstContent(message api.PyrisMessage) storedContent {
	contents := api.Value(message.Contents)
	if len(contents) == 0 {
		return storedContent{}
	}
	return readContent(contents[0])
}

func historyWithoutSummaries(history []api.PyrisMessage) []api.PyrisMessage {
	out := make([]api.PyrisMessage, 0, len(history))
	for _, message := range history {
		if message.Sender != api.SUMMARY {
			out = append(out, message)
		}
	}
	return out
}

func filterHistory(history []api.PyrisMessage) []api.PyrisMessage {
	out := make([]api.PyrisMessage, 0, len(history))
	for _, message := range history {
		content := firstContent(message)
		if content.Text != nil && strings.TrimSpace(*content.Text) != "" ||
			len(content.JSON) != 0 || content.Image != "" || content.ToolText != nil {
			out = append(out, message)
		}
	}
	return out
}

func recentHistory(history []api.PyrisMessage) []api.PyrisMessage {
	return history[max(0, len(history)-recentHistoryLimit):]
}

func latestUserText(history []api.PyrisMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Sender == api.USER {
			return api.Value(firstContent(history[i]).Text)
		}
	}
	return ""
}

func languageTurns(history []api.PyrisMessage) []languageTurn {
	turns := make([]languageTurn, 0, len(history))
	for _, message := range history {
		role := string(message.Sender)
		if message.Sender == api.LLM {
			role = "ASSISTANT"
		}
		var texts []string
		for _, content := range api.Value(message.Contents) {
			if text := readContent(content).Text; text != nil {
				texts = append(texts, *text)
			}
		}
		turns = append(turns, languageTurn{Role: role, Text: strings.Join(texts, " ")})
	}
	return turns
}

func promptHistory(system, summary string, history []api.PyrisMessage, turnContext string, sanitize bool) []llm.Message {
	prompt := make([]llm.Message, 0, len(history)+3)
	prompt = append(prompt, textMessage("system", system))
	if summary != "" {
		if sanitize {
			summary = search.StripSourceMarkers(summary)
		}
		prompt = append(prompt, textMessage("user", summaryMessage(summary)))
	}
	for _, message := range history {
		if converted := historyMessage(message, sanitize); converted != nil {
			prompt = append(prompt, converted)
		}
	}
	if turnContext != "" {
		prompt = append(prompt, textMessage("system", turnContext))
	}
	return prompt
}

func historyMessage(message api.PyrisMessage, sanitize bool) llm.Message {
	switch message.Sender {
	case api.CTXSWAP:
		return textMessage("system", describeContextSwitch(firstContent(message).JSON))
	case api.COMMAND:
		return textMessage("system", describeCommand(firstContent(message).JSON))
	case api.TOOL:
		// A stored tool response has no corresponding provider tool-call ID in
		// a later run's model prompt. Keep the text as conversation context.
		content := firstContent(message)
		return textMessage("system", "Earlier tool result: "+api.Value(content.ToolText))
	case api.SUMMARY:
		return nil
	}

	var role string
	switch message.Sender {
	case api.USER:
		role = "user"
	case api.LLM:
		role = "assistant"
	case api.SYSTEM, api.ARTIFACT:
		role = "system"
	default:
		return nil
	}
	var texts []string
	var parts []any
	var hasImage bool
	for _, item := range api.Value(message.Contents) {
		content := readContent(item)
		if content.Image != "" && role == "user" {
			hasImage = true
			parts = append(parts, map[string]any{
				"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + content.Image, "detail": "high"},
			})
		}
		text := api.Value(content.Text)
		if text == "" && len(content.JSON) != 0 {
			text = describeJSON(content.JSON)
		}
		if text != "" {
			// Only answers contain our markers. A student may paste code
			// such as arr[src:dst].
			if sanitize && role == "assistant" {
				text = search.StripSourceMarkers(text)
			}
			texts = append(texts, text)
			parts = append(parts, map[string]any{"type": "text", "text": text})
		}
	}
	if hasImage {
		return llm.Message{"role": role, "content": parts}
	}
	text := strings.Join(texts, "\n\n")
	if message.Sender == api.ARTIFACT {
		text = "Previous suggestion: " + text
	}
	return textMessage(role, text)
}

func describeContextSwitch(raw json.RawMessage) string {
	var marker struct {
		Transition string `json:"transition"`
		EntityID   *int   `json:"entityId"`
		Name       string `json:"name"`
	}
	_ = json.Unmarshal(raw, &marker)
	id := "None"
	if marker.EntityID != nil {
		id = fmt.Sprint(*marker.EntityID)
	}
	switch marker.Transition {
	case "added":
		return fmt.Sprintf("[context_switch] The student added the context '%s' with ID '%s' to the chat.", marker.Name, id)
	case "removed":
		return "[context_switch] The student removed the active context and returned to the course-level chat."
	case "changed":
		return fmt.Sprintf("[context_switch] The student switched the chat context to '%s' with ID '%s'.", marker.Name, id)
	default:
		return fmt.Sprintf("[context_switch] The student changed the chat context to '%s' with ID '%s'.", marker.Name, id)
	}
}

type pointOutParameters struct {
	LectureUnitID   int      `json:"lectureUnitId"`
	Page            *int     `json:"page,omitempty"`
	Timestamp       *float64 `json:"timestamp,omitempty"`
	LectureUnitName string   `json:"lectureUnitName,omitempty"`
	DisplayPage     *int     `json:"displayPage,omitempty"`
}

func describeCommand(raw json.RawMessage) string {
	var command struct {
		Type       string          `json:"type"`
		Parameters json.RawMessage `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &command); err != nil || command.Type == "" || len(command.Parameters) == 0 {
		return "Iris performed an action in the student's view earlier in this conversation."
	}
	if command.Type != "pointOut" {
		return fmt.Sprintf("Iris performed a '%s' action in the student's view earlier in this conversation.", command.Type)
	}
	var p pointOutParameters
	if err := json.Unmarshal(command.Parameters, &p); err != nil || p.LectureUnitID <= 0 ||
		p.Page == nil && p.Timestamp == nil || p.Page != nil && *p.Page < 1 ||
		p.Timestamp != nil && *p.Timestamp < 0 || p.DisplayPage != nil && *p.DisplayPage < 1 {
		return "Earlier in this conversation, Iris pointed the student to a position in the combined view."
	}
	var targets []string
	if p.Page != nil {
		if p.DisplayPage != nil {
			targets = append(targets, fmt.Sprintf("the slide on page %d", *p.DisplayPage))
		} else {
			targets = append(targets, "a slide")
		}
	}
	if p.Timestamp != nil {
		targets = append(targets, fmt.Sprintf("the video at %.0fs", math.RoundToEven(*p.Timestamp)))
	}
	unit := fmt.Sprintf("lecture unit %d", p.LectureUnitID)
	if p.LectureUnitName != "" {
		unit = fmt.Sprintf("lecture unit '%s' (id %d)", p.LectureUnitName, p.LectureUnitID)
	}
	return fmt.Sprintf("Earlier in this conversation, Iris pointed the student to %s of %s in the combined view.",
		strings.Join(targets, " and "), unit)
}

type quizOption struct {
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

type quizResponse struct {
	QuestionIndex *int `json:"questionIndex"`
	SelectedIndex *int `json:"selectedIndex"`
	Submitted     bool `json:"submitted"`
}

type quizQuestion struct {
	Type        string        `json:"type,omitempty"`
	Question    *string       `json:"question"`
	Options     []quizOption  `json:"options"`
	Explanation string        `json:"explanation"`
	Source      *string       `json:"source,omitempty"`
	Response    *quizResponse `json:"response,omitempty"`
}

func describeJSON(raw json.RawMessage) string {
	var widget struct {
		Type string `json:"type"`
		quizQuestion
		Questions []quizQuestion `json:"questions"`
		Responses []quizResponse `json:"responses"`
	}
	err := json.Unmarshal(raw, &widget)
	if err == nil && widget.Type == "mcq" && widget.Question != nil {
		return clipQuizDescription("[" + describeQuizQuestion(widget.quizQuestion, 0, widget.Response) + "]")
	}
	if err == nil && widget.Type == "mcq-set" && len(widget.Questions) > 0 {
		responses := make(map[int]*quizResponse, len(widget.Responses))
		for i := range widget.Responses {
			if index := widget.Responses[i].QuestionIndex; index != nil {
				responses[*index] = &widget.Responses[i]
			}
		}
		questions := make([]string, 0, len(widget.Questions))
		for i, q := range widget.Questions {
			if q.Question == nil {
				break
			}
			response := responses[i]
			if response == nil {
				response = q.Response
			}
			questions = append(questions, describeQuizQuestion(q, i+1, response))
		}
		if len(questions) == len(widget.Questions) {
			return clipQuizDescription("[" + strings.Join(questions, "\n") + "]")
		}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err == nil {
		text := clipRunes(jsonText(value), 2000)
		if _, ok := value.(map[string]any); ok {
			return "[Structured content: " + text + "]"
		}
		return text
	}
	return clipRunes(string(raw), 2000)
}

func clipQuizDescription(text string) string {
	shortened := clipRunes(text, 12000)
	if len(shortened) != len(text) {
		return shortened + " [...]]"
	}
	return text
}

func describeQuizQuestion(q quizQuestion, number int, response *quizResponse) string {
	label := "Quiz question"
	if number > 0 {
		label += fmt.Sprint(" ", number)
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%s shown to the student: %s", label, *q.Question)
	for i, option := range q.Options {
		fmt.Fprintf(&text, "\n  %d) %s", i+1, option.Text)
		if option.Correct {
			text.WriteString(" (correct)")
		}
	}
	if q.Explanation != "" {
		fmt.Fprintf(&text, "\n  Explanation: %s", q.Explanation)
	}
	if response != nil && response.Submitted && response.SelectedIndex != nil &&
		*response.SelectedIndex >= 0 && *response.SelectedIndex < len(q.Options) {
		selected := *response.SelectedIndex
		verdict := "incorrect"
		if q.Options[selected].Correct {
			verdict = "correct"
		}
		fmt.Fprintf(&text, "\n  The student answered option %d (%s).", selected+1, verdict)
	} else {
		text.WriteString("\n  The student has not answered it yet.")
	}
	return text.String()
}
