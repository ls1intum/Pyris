package chat

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

func (c *chatRun) activeProblemStatement() string {
	if c.switchTo != nil {
		exercise, _ := c.findExercise(c.switchTo.EntityID)
		return api.Value(exercise.ProblemStatement)
	}
	_, _, statement, _, _, _ := c.exerciseDetails()
	return statement
}

func (c *chatRun) reviewDraft(ctx context.Context, draft string) string {
	prompt := prompts.Render("exercise_chat_guide_prompt", prompts.Data{
		"problem_statement": c.activeProblemStatement(), "support_level": supportLevel(c.Settings),
	})
	role := c.Role("chat_pipeline", "guide")
	if _, err := c.Clients.Models.Resolve(role); err != nil {
		role = c.Role("chat_pipeline", "chat")
	}
	modelRequest := llm.ChatRequest{
		Role: role, PipelineID: chatBilling(c.request.ChatMode), Temperature: api.Ptr(0.5), MaxTokens: 16000,
		Messages: []llm.Message{llm.TextMessage("system", prompt), llm.TextMessage("user", draft)},
	}
	const accepted = "!ok!"
	if c.request.ChatMode == api.PROGRAMMINGEXERCISECHAT && api.Value(c.Settings.StreamResponse) {
		modelRequest.OnDelta = func(delta string) {
			c.Reporter.AppendDraft(delta, func(text string) string {
				if strings.HasPrefix(accepted, strings.TrimSpace(text)) {
					return ""
				}
				return cleanDraft(text)
			})
		}
		modelRequest.OnReset = c.Reporter.ResetDraft
	}

	review, err := c.Chat(ctx, modelRequest)
	if strings.TrimSpace(review.Text) == accepted {
		return draft
	}
	if err != nil || strings.TrimSpace(review.Text) == "" {
		// If a small guide model is unavailable the earlier valid answer
		// can still go to the client, and billed usage survives.
		if modelRequest.OnReset != nil {
			modelRequest.OnReset()
		}
		return draft
	}
	return review.Text
}
