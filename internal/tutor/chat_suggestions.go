package tutor

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
)

func (c *chatRun) suggestions(ctx context.Context, variant string, history []api.PyrisMessage, answer, language string) []string {
	problem := c.guideProblemStatement()
	if problem == "" {
		problem = "No problem statement provided."
	}
	prompt := renderPrompt("interaction_suggestion_prompt", promptData{
		"variant": variant, "language": language, "problem_statement": problem,
	})
	messages := promptHistory(prompt, "", history[max(0, len(history)-4):], "", false)
	messages = append(messages, textMessage("assistant", answer),
		textMessage("user", "Suggest the two follow-up questions for the conversation above."))
	temperature := 0.6
	if c.local() {
		temperature = 0.3
	}
	req := llm.ChatRequest{
		Role: c.sideRole("interaction_suggestion_pipeline", variant, "chat"), PipelineID: "IRIS_INTERACTION_SUGGESTION",
		Messages: messages, Temperature: api.Ptr(temperature),
		ResponseFormat: schemaResponse("Questions", "Follow-up questions the student may click.", jsonObject(
			property{"questions", map[string]any{"type": "array", "items": plainString(), "description": "questions that students may ask"}},
		)),
	}
	result, err := c.chat(ctx, req)
	questions := []string{}
	var output struct{ Questions []string }
	if err == nil && json.Unmarshal([]byte(unwrapJSON(result.Text)), &output) == nil {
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
