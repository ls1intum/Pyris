package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

const (
	quizPlaceholder  = "[MCQ_RESULT]"
	maxQuizQuestions = 10
)

func (c *chatRun) quizTool(history []api.PyrisMessage) tool {
	const name = "generate_mcq_questions"
	return tool{
		name: name, description: describeTool(name),
		parameters: []toolParameter{{name: "command", kind: "string"}, {name: "count", kind: "integer", optional: true}},
		invoke: func(ctx context.Context, args toolArguments) (any, error) {
			return c.generateQuiz(ctx, history, args.text("command"), args.integer("count"))
		},
	}
}

func (c *chatRun) generateQuiz(ctx context.Context, history []api.PyrisMessage, command string, count int) (string, error) {
	remaining := maxQuizQuestions - len(c.quiz)
	if remaining <= 0 {
		return "The quiz of this answer already has 10 questions, the most it can hold. No question was added.", nil
	}
	count = max(1, count)
	if remaining < count {
		count = remaining
		fit := "questions fit"
		if count == 1 {
			fit = "question fits"
		}
		command += fmt.Sprintf("\n\nOnly %d more %s into this quiz: generate exactly %d.", count, fit, count)
	}
	var material string
	if c.material.allowLecture {
		scope := c.lectureScope()
		scope.LectureUnitID = nil
		material, _ = c.svc.retrieval.MCQMaterial(ctx, scope)
	}
	previousLanguage := previousReplyLanguage(languageTurns(history), api.Value(c.dto.User.LangKey))
	contextText := quizHistory(history)
	c.reporter.Update(nil)
	if count == 1 {
		c.reporter.Update(nil)
		result := c.generateQuestion(ctx, command, previousLanguage, contextText, material)
		c.usage = append(c.usage, result.usage...)
		if result.err != nil {
			return "", result.err
		}
		c.quizSet = c.quizSet || len(c.quiz) > 0
		c.quiz = append(c.quiz, result.question)
		return quizPlaceholder, nil
	}
	generated := c.generateQuestions(ctx, command, count, previousLanguage, contextText, material)
	if len(generated) == 0 {
		return "", errors.New("no MCQ question could be generated")
	}
	c.quizSet = true
	c.quiz = append(c.quiz, generated...)
	return quizPlaceholder, nil
}

func quizHistory(history []api.PyrisMessage) string {
	var lines []string
	for _, message := range history[max(0, len(history)-5):] {
		for _, content := range api.Value(message.Contents) {
			if text := readContent(content).Text; text != nil && *text != "" {
				lines = append(lines, string(message.Sender)+": "+*text)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (c *chatRun) quizRequest(prompt string) llm.ChatRequest {
	return llm.ChatRequest{
		Role: c.sideRole("mcq_generation_pipeline", "default", "chat"), PipelineID: "IRIS_MCQ_GENERATION_PIPELINE",
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.7),
	}
}

type questionResult struct {
	question quizQuestion
	usage    []llm.Usage
	err      error
}

func (c *chatRun) generateQuestion(ctx context.Context, command, language, history, material string) questionResult {
	prompt := renderPrompt("mcq_generation_prompt", promptData{
		"command": command, "language": language, "chat_history_text": history, "lecture_content": material,
	})
	result, err := c.svc.models.Chat(ctx, c.quizRequest(prompt))
	out := questionResult{usage: result.Usage, err: err}
	if err == nil {
		if out.question, out.err = parseQuizQuestion(result.Text); out.err != nil {
			slog.WarnContext(ctx, "Generated quiz question is unusable", "error", out.err)
		}
	}
	return out
}

func (c *chatRun) generateQuestions(ctx context.Context, command string, count int, language, history, material string) []quizQuestion {
	prompt := fmt.Sprintf("You are a teaching assistant preparing quiz questions.\nStudent request: \"%s\"\n", command)
	if history != "" {
		prompt += "\nConversation context:\n" + history + "\n"
	}
	if material != "" {
		prompt += "\nLecture material (subtopics MUST come from this material):\n" + material + "\n"
	}
	from := ""
	if material != "" {
		from = "from the lecture material above "
	}
	prompt += fmt.Sprintf("\nGenerate exactly %d distinct subtopics or aspects %sthat would each make a good multiple-choice question. "+
		"Each subtopic should test a different concept or fact.\nRespond with ONLY a JSON array of short strings, nothing else. "+
		"Example: [\"definition of X\", \"difference between X and Y\", \"application of Z\"]\n", count, from)
	topics, err := c.chat(ctx, c.quizRequest(prompt))
	if err != nil && ctx.Err() != nil {
		return nil
	}
	var subtopics []string
	if err == nil {
		scanJSON(topics.Text, func(value json.RawMessage) bool {
			var raw []json.RawMessage
			if value[0] != '[' || json.Unmarshal(value, &raw) != nil || len(raw) == 0 {
				return false
			}
			topics := make([]string, len(raw))
			for i, entry := range raw {
				if entry[0] != '"' || json.Unmarshal(entry, &topics[i]) != nil {
					return false
				}
			}
			subtopics = topics
			return true
		})
	}
	questions := make([]quizQuestion, 0, count)
	if len(subtopics) == 0 {
		return c.generateSequential(ctx, command, count, language, history, material)
	}

	for len(subtopics) < count {
		subtopics = append(subtopics, fmt.Sprintf("another aspect of the topic (question %d)", len(subtopics)+1))
	}
	var workers guard.WaitGroup
	results := make([]questionResult, count)
	for i, topic := range subtopics[:count] {
		results[i].err = errors.New("question was not generated")
		workers.Go(ctx, func() {
			instruction := "Generate exactly 1 multiple-choice question about: " + topic +
				"\nUse the single MCQ format (type: mcq), NOT mcq-set.\nTopic context: " + command
			results[i] = c.generateQuestion(ctx, instruction, language, history, material)
		})
	}
	workers.Wait()
	for _, result := range results {
		c.usage = append(c.usage, result.usage...)
		if result.err == nil {
			questions = append(questions, result.question)
		}
	}
	for range count - len(questions) {
		if ctx.Err() != nil {
			break
		}
		result := c.generateQuestion(ctx, command+"\n\nGenerate exactly 1 question.", language, history, material)
		c.usage = append(c.usage, result.usage...)
		if result.err == nil {
			questions = append(questions, result.question)
		}
	}
	return questions
}

func (c *chatRun) generateSequential(ctx context.Context, command string, count int, language, history, material string) []quizQuestion {
	var generated []quizQuestion
	for i := 1; i <= count && ctx.Err() == nil; i++ {
		instruction := fmt.Sprintf("%s\n\nGenerate exactly 1 question (question %d of %d). Cover a different aspect or subtopic than previous questions.",
			command, i, count)
		if len(generated) > 0 {
			instruction += "\n\nQuestions already generated (do NOT repeat these):"
			for _, q := range generated {
				instruction += "\n- " + api.Value(q.Question)
			}
		}
		result := c.generateQuestion(ctx, instruction, language, history, material)
		c.usage = append(c.usage, result.usage...)
		if result.err == nil {
			generated = append(generated, result.question)
		}
	}
	return generated
}

func scanJSON(text string, accept func(json.RawMessage) bool) bool {
	for {
		start := strings.IndexAny(text, "{[")
		if start < 0 {
			return false
		}
		text = text[start:]
		decoder := json.NewDecoder(strings.NewReader(text))
		var value json.RawMessage
		if err := decoder.Decode(&value); err == nil {
			if accept(value) {
				return true
			}
			text = text[decoder.InputOffset():]
		} else {
			text = text[1:]
		}
	}
}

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

func insertQuiz(answer string, questions []quizQuestion, set bool) string {
	if len(questions) == 0 {
		// A model may echo the placeholder even when no quiz was generated.
		return strings.ReplaceAll(answer, quizPlaceholder, "")
	}
	cleaned := make([]quizQuestion, len(questions))
	for i, q := range questions {
		q.Question = api.Ptr(strings.TrimSpace(search.StripSourceMarkers(*q.Question)))
		q.Explanation = strings.TrimSpace(search.StripSourceMarkers(q.Explanation))
		q.Options = append([]quizOption(nil), q.Options...)
		for option := range q.Options {
			q.Options[option].Text = strings.TrimSpace(search.StripSourceMarkers(q.Options[option].Text))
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
