package chat

// This file suggests what the student could ask next.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// followUpQuestions returns up to two questions that the student can click.
// variant is "course" or "exercise". The list is empty if the request fails,
// but never nil.
func (c *chatRun) followUpQuestions(ctx context.Context, variant string, history []api.PyrisMessage, answer, language string) []string {
	problemStatement := c.activeProblemStatement()
	if problemStatement == "" {
		problemStatement = "No problem statement provided."
	}
	prompt := prompts.Render("interaction_suggestion_prompt", prompts.Data{
		"variant": variant, "language": language, "problem_statement": problemStatement,
	})
	messages := conversation.ModelMessages(prompt, "", history[max(0, len(history)-4):], "", false)
	messages = append(messages, llm.TextMessage("assistant", answer),
		llm.TextMessage("user", "Suggest the two follow-up questions for the conversation above."))
	temperature := 0.6
	if c.IsLocal() {
		temperature = 0.3
	}
	modelRequest := llm.ChatRequest{
		Role: c.VariantRole("interaction_suggestion_pipeline", variant, "chat"), PipelineID: "IRIS_INTERACTION_SUGGESTION",
		Messages: messages, Temperature: api.Ptr(temperature),
		ResponseFormat: modeltext.ResponseFormat("Questions", "Follow-up questions the student may click.", modeltext.ObjectSchema(
			modeltext.Property{Name: "questions", Schema: map[string]any{"type": "array", "items": modeltext.StringSchema(), "description": "questions that students may ask"}},
		)),
	}
	result, err := c.Chat(ctx, modelRequest)
	questions := []string{}
	var output struct{ Questions []string }
	if err == nil && json.Unmarshal([]byte(modeltext.UnwrapJSON(result.Text)), &output) == nil {
		for _, question := range output.Questions {
			if text := strings.TrimSpace(question); text != "" {
				questions = append(questions, text)
			}
			if len(questions) == 2 {
				break
			}
		}
	}
	return questions
}
