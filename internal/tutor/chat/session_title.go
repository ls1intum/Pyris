package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

func (c *chatRun) sessionTitle(ctx context.Context, current string, history []api.PyrisMessage, output, language string) string {
	if output == "" || ctx.Err() != nil {
		return ""
	}
	window := conversation.Recent(history)
	for i := len(window) - 1; i >= 0; i-- {
		if window[i].Sender == api.CTXSWAP {
			window = window[i+1:]
			break
		}
	}
	messages := make([]string, 0, len(window)+1)
	for _, message := range window {
		if text := conversation.FirstContent(message).Text; text != nil {
			role := "Assistant"
			if message.Sender == api.USER {
				role = "User"
			}
			messages = append(messages, role+": "+*text)
		}
	}
	messages = append(messages, "Assistant: "+output)
	messages = messages[max(0, len(messages)-10):]
	for i, message := range messages {
		text := strings.TrimSpace(strings.ReplaceAll(message, "\n", " "))
		if len(pythontext.Prefix(text, 400)) < len(text) {
			text = strings.TrimRight(pythontext.Prefix(text, 397), " \t\r") + "..."
		}
		messages[i] = fmt.Sprintf("%d. %s", i+1, text)
	}

	prompt := prompts.Render("session_title_generation_prompt", prompts.Data{"language": language})
	req := llm.ChatRequest{
		Role: c.VariantRole("session_title_generation_pipeline", "default", "chat"), PipelineID: "IRIS_SESSION_TITLE_GENERATION_PIPELINE",
		Messages: []llm.Message{
			llm.TextMessage("system", prompt),
			llm.TextMessage("user", "Current title: "+strings.TrimSpace(current)+"\nRecent messages (oldest first, newest last):\n"+strings.Join(messages, "\n")),
		},
		Temperature: api.Ptr(0.0), MaxTokens: 16000,
		ResponseFormat: modeltext.ResponseFormat("TitleDecision", "Whether to keep the chat title, and the new title when it changes.", modeltext.ObjectSchema(
			modeltext.Property{Name: "decision", Schema: map[string]any{"type": "string", "enum": []string{"keep", "update"}}},
			modeltext.Property{Name: "title", Schema: map[string]any{"anyOf": []any{modeltext.StringSchema(), map[string]any{"type": "null"}},
				"description": "The new title (2-5 words) when decision is update, else null"}},
		)),
	}
	result, err := c.Chat(ctx, req)
	var title struct {
		Decision string
		Title    string
	}
	if err == nil && json.Unmarshal([]byte(modeltext.UnwrapJSON(result.Text)), &title) == nil && title.Decision == "update" {
		return strings.TrimSpace(title.Title)
	}
	return ""
}
