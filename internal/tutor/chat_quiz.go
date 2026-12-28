package tutor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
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
