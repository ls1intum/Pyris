package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
	"github.com/ls1intum/Pyris/internal/tutor/quiz"
	"github.com/ls1intum/Pyris/internal/tutor/replylanguage"
)

func (c *chatRun) quizTool(history []api.PyrisMessage) agent.Tool {
	const name = "generate_mcq_questions"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name),
		Parameters: []agent.Parameter{{Name: "command", Kind: "string"}, {Name: "count", Kind: "integer", Optional: true}},
		Invoke: func(ctx context.Context, args agent.Arguments) (any, error) {
			return c.generateQuiz(ctx, history, args.Text("command"), args.Integer("count"))
		},
	}
}

func (c *chatRun) generateQuiz(ctx context.Context, history []api.PyrisMessage, command string, count int) (string, error) {
	remaining := quiz.MaxQuestions - len(c.quiz)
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
	if c.material.HasLectures {
		scope := c.lectureScope()
		scope.LectureUnitID = nil
		material, _ = c.Clients.Retrieval.MCQMaterial(ctx, scope)
	}
	generator := quiz.Generator{
		Run: &c.Run, Material: material, Conversation: quizHistory(history),
		Language: replylanguage.Previous(conversation.LanguageTurns(history), api.Value(c.dto.User.LangKey)),
	}
	c.Reporter.Update(nil)
	if count == 1 {
		c.Reporter.Update(nil)
		question, err := generator.Question(ctx, command)
		if err != nil {
			return "", err
		}
		c.quizSet = c.quizSet || len(c.quiz) > 0
		c.quiz = append(c.quiz, question)
		return quiz.Placeholder, nil
	}
	generated := generator.Questions(ctx, command, count)
	if len(generated) == 0 {
		return "", errors.New("no MCQ question could be generated")
	}
	c.quizSet = true
	c.quiz = append(c.quiz, generated...)
	return quiz.Placeholder, nil
}

func quizHistory(history []api.PyrisMessage) string {
	var lines []string
	for _, message := range history[max(0, len(history)-5):] {
		for _, content := range api.Value(message.Contents) {
			if text := conversation.ReadContent(content).Text; text != nil && *text != "" {
				lines = append(lines, string(message.Sender)+": "+*text)
			}
		}
	}
	return strings.Join(lines, "\n")
}
