package tutor

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
)

func (c *chatRun) guideProblemStatement() string {
	if c.switchTo != nil {
		exercise, _ := c.exercise(c.switchTo.EntityID)
		return api.Value(exercise.ProblemStatement)
	}
	_, _, statement, _, _, _ := c.exerciseDetails()
	return statement
}

func (c *chatRun) guide(ctx context.Context, draft string) string {
	prompt := renderPrompt("exercise_chat_guide_prompt", promptData{
		"problem_statement": c.guideProblemStatement(), "support_level": supportLevel(c.settings),
	})
	role := c.role("chat_pipeline", "guide")
	if _, err := c.svc.models.Resolve(role); err != nil {
		role = c.role("chat_pipeline", "chat")
	}
	req := llm.ChatRequest{
		Role: role, PipelineID: chatBilling(c.dto.ChatMode), Temperature: api.Ptr(0.5), MaxTokens: 16000,
		Messages: []llm.Message{textMessage("system", prompt), textMessage("user", draft)},
	}
	const ok = "!ok!"
	if c.dto.ChatMode == api.PROGRAMMINGEXERCISECHAT && api.Value(c.settings.StreamResponse) {
		req.OnDelta = func(delta string) {
			c.reporter.Delta(delta, func(text string) string {
				if strings.HasPrefix(ok, strings.TrimSpace(text)) {
					return ""
				}
				return chatDraft(text)
			})
		}
		req.OnReset = c.reporter.ResetDelta
	}

	checked, err := c.chat(ctx, req)
	if strings.TrimSpace(checked.Text) == ok {
		return draft
	}
	if err != nil || strings.TrimSpace(checked.Text) == "" {
		// If a small guide model is unavailable the earlier valid answer
		// can still go to the client, and billed usage survives.
		if req.OnReset != nil {
			req.OnReset()
		}
		return draft
	}
	return checked.Text
}
