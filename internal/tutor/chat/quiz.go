package chat

// This file lets the model generate a quiz.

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

// quizTool returns the tool with which the model adds questions to the quiz of
// its answer. history is the conversation that the questions can refer to.
func (c *chatRun) quizTool(history []api.PyrisMessage) agent.Tool {
	const name = "generate_mcq_questions"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name),
		Parameters: []agent.Parameter{{Name: "command", Type: "string"}, {Name: "count", Type: "integer", Optional: true}},
		Invoke: func(ctx context.Context, arguments agent.Arguments) (any, error) {
			return c.generateQuiz(ctx, history, arguments.Text("command"), arguments.Integer("count"))
		},
	}
}

// generateQuiz adds questions to the quiz of this answer and returns what the
// model has to write into its text. Several calls in one answer extend the same
// quiz.
func (c *chatRun) generateQuiz(ctx context.Context, history []api.PyrisMessage, command string, count int) (string, error) {
	remaining := quiz.MaxQuestions - len(c.quizQuestions)
	if remaining <= 0 {
		return "The quiz of this answer already has 10 questions, the most it can hold. No question was added.", nil
	}
	count = max(1, count)
	if remaining < count {
		count = remaining
		phrase := "questions fit"
		if count == 1 {
			phrase = "question fits"
		}
		command += fmt.Sprintf("\n\nOnly %d more %s into this quiz: generate exactly %d.", count, phrase, count)
	}
	var material string
	if c.material.HasLectures {
		scope := c.lectureScope()
		scope.LectureUnitID = nil
		material, _ = c.Clients.Retrieval.QuizMaterial(ctx, scope)
	}
	generator := quiz.Generator{
		Run: &c.Run, Material: material, Conversation: recentMessages(history),
		Language: replylanguage.Previous(conversation.LanguageTurns(history), api.Value(c.request.User.LangKey)),
	}
	c.Reporter.Update(nil)
	if count == 1 {
		c.Reporter.Update(nil)
		question, err := generator.GenerateOne(ctx, command)
		if err != nil {
			return "", err
		}
		c.isQuizSet = c.isQuizSet || len(c.quizQuestions) > 0
		c.quizQuestions = append(c.quizQuestions, question)
		return quiz.Placeholder, nil
	}
	generated := generator.GenerateSeveral(ctx, command, count)
	if len(generated) == 0 {
		return "", errors.New("no MCQ question could be generated")
	}
	c.isQuizSet = true
	c.quizQuestions = append(c.quizQuestions, generated...)
	return quiz.Placeholder, nil
}

// recentMessages returns the last five messages as text.
func recentMessages(history []api.PyrisMessage) string {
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
