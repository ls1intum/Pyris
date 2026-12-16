package tutor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

func chatDraft(text string) string {
	draft := strings.ReplaceAll(search.CitationFreeDraft(text), quizPlaceholder, "")
	for size := min(len(quizPlaceholder)-1, len(draft)); size > 0; size-- {
		if strings.HasSuffix(draft, quizPlaceholder[:size]) {
			return draft[:len(draft)-size]
		}
	}
	return draft
}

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
		stream := &deltaBuffer{reporter: c.reporter, transform: func(text string) string {
			if strings.HasPrefix(ok, strings.TrimSpace(text)) {
				return ""
			}
			return chatDraft(text)
		}}
		req.OnDelta = stream.emit
		req.OnReset = stream.reset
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

func jsonObject(properties map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type": "object", "properties": properties, "required": required, "additionalProperties": false,
	}
}

func jsonArray(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func schemaResponse(name string, schema map[string]any) map[string]any {
	return map[string]any{"type": "json_schema", "json_schema": map[string]any{
		"name": name, "strict": true, "schema": schema,
	}}
}

func plainString() map[string]any { return map[string]any{"type": "string"} }

func cleanCitationLabel(text string) string {
	return strings.Join(strings.Fields(strings.NewReplacer(":", " -", "]", ")", "[", "(").Replace(text)), " ")
}

func (c *chatRun) addCitations(ctx context.Context, answer, language string) string {
	registry := c.material.citations
	ids := search.CitedSourceIDs(answer, registry)
	labels := map[int]search.CitationLabel{}
	if len(ids) != 0 && ctx.Err() == nil {
		excerpts := make([]string, 0, len(ids))
		for _, id := range ids {
			if source, ok := registry.Citable(id); ok {
				excerpts = append(excerpts, fmt.Sprintf("Source %d:\n%s", id, clipRunes(strings.TrimSpace(source.Content), 1500)))
			}
		}
		prompt := renderPrompt("citation_label_prompt", promptData{"language": language, "sources": strings.Join(excerpts, "\n\n")})
		req := llm.ChatRequest{
			Role: c.sideRole("citation_pipeline", "default", "keyword_summary"), PipelineID: "IRIS_CITATION_PIPELINE",
			Messages: []llm.Message{textMessage("user", prompt)}, Temperature: api.Ptr(0.0),
			ResponseFormat: schemaResponse("CitationLabels", jsonObject(map[string]any{
				"labels": jsonArray(jsonObject(map[string]any{
					"source": map[string]any{"type": "integer"}, "keyword": plainString(), "summary": plainString(),
				}, "source", "keyword", "summary")),
			}, "labels")),
		}
		result, err := c.chat(ctx, req)
		var rendered struct {
			Labels []struct {
				Source  int    `json:"source"`
				Keyword string `json:"keyword"`
				Summary string `json:"summary"`
			} `json:"labels"`
		}
		if err == nil && json.Unmarshal([]byte(unwrapFence(result.Text, "json")), &rendered) == nil {
			for _, label := range rendered.Labels {
				labels[label.Source] = search.CitationLabel{
					Keyword: cleanCitationLabel(label.Keyword), Summary: cleanCitationLabel(label.Summary),
				}
			}
		}
	}
	return search.RenderCitations(answer, registry, labels)
}

func (c *chatRun) sessionTitle(ctx context.Context, current string, history []api.PyrisMessage, output, language string) string {
	if output == "" || ctx.Err() != nil {
		return ""
	}
	window := recentHistory(history)
	for i := len(window) - 1; i >= 0; i-- {
		if window[i].Sender == api.CTXSWAP {
			window = window[i+1:]
			break
		}
	}
	messages := make([]string, 0, len(window)+1)
	for _, message := range window {
		if text := firstContent(message).Text; text != nil {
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
		if len(clipRunes(text, 400)) < len(text) {
			text = strings.TrimRight(clipRunes(text, 397), " \t\r") + "..."
		}
		messages[i] = fmt.Sprintf("%d. %s", i+1, text)
	}

	prompt := renderPrompt("session_title_generation_prompt", promptData{"language": language})
	req := llm.ChatRequest{
		Role: c.sideRole("session_title_generation_pipeline", "default", "chat"), PipelineID: "IRIS_SESSION_TITLE_GENERATION_PIPELINE",
		Messages: []llm.Message{
			textMessage("system", prompt),
			textMessage("user", "Current title: "+strings.TrimSpace(current)+"\nRecent messages (oldest first, newest last):\n"+strings.Join(messages, "\n")),
		},
		Temperature: api.Ptr(0.0), MaxTokens: 16000,
		ResponseFormat: schemaResponse("TitleDecision", jsonObject(map[string]any{
			"decision": map[string]any{"type": "string", "enum": []string{"keep", "update"}},
			"title": map[string]any{"anyOf": []any{plainString(), map[string]any{"type": "null"}},
				"description": "The new title (2-5 words) when decision is update, else null"},
		}, "decision", "title")),
	}
	result, err := c.chat(ctx, req)
	var title struct {
		Decision string
		Title    string
	}
	if err == nil && json.Unmarshal([]byte(unwrapFence(result.Text, "json")), &title) == nil && title.Decision == "update" {
		return strings.TrimSpace(title.Title)
	}
	return ""
}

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
		ResponseFormat: schemaResponse("Questions", jsonObject(map[string]any{
			"questions": map[string]any{"type": "array", "items": plainString(), "description": "questions that students may ask"},
		}, "questions")),
	}
	result, err := c.chat(ctx, req)
	questions := []string{}
	var output struct{ Questions []string }
	if err == nil && json.Unmarshal([]byte(unwrapFence(result.Text, "json")), &output) == nil {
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
