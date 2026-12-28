package chat

// This file protects students from getting the solution.

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// activeProblemStatement returns the task of the exercise after a switch, or an
// empty string.
func (c *chatRun) activeProblemStatement() string {
	if c.switchTo != nil {
		exercise, _ := c.findExercise(c.switchTo.EntityID)
		return api.Value(exercise.ProblemStatement)
	}
	_, _, statement, _, _, _ := c.exerciseDetails()
	return statement
}

// reviewDraft lets a second model check an answer about a programming exercise.
// It returns the draft if the model accepts it, and otherwise the version of
// the model without the code that a student could copy.
//
// If the review fails, the draft is returned. The model that has written it was
// told not to give a solution either.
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
		// A part of the review can already be visible as the draft.
		if modelRequest.OnReset != nil {
			modelRequest.OnReset()
		}
		return draft
	}
	return review.Text
}
