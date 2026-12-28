package conversation

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/citation"
)

func ModelMessages(systemPrompt, summary string, history []api.PyrisMessage, turnContext string, stripMarkers bool) []llm.Message {
	messages := make([]llm.Message, 0, len(history)+3)
	messages = append(messages, llm.TextMessage("system", systemPrompt))
	if summary != "" {
		if stripMarkers {
			summary = citation.StripSourceMarkers(summary)
		}
		messages = append(messages, llm.TextMessage("user", summaryMessage(summary)))
	}
	for _, message := range history {
		if converted := ModelMessage(message, stripMarkers); converted != nil {
			messages = append(messages, converted)
		}
	}
	if turnContext != "" {
		messages = append(messages, llm.TextMessage("system", turnContext))
	}
	return messages
}

func ModelMessage(message api.PyrisMessage, stripMarkers bool) llm.Message {
	switch message.Sender {
	case api.CTXSWAP:
		return llm.TextMessage("system", describeContextSwitch(FirstContent(message).JSON))
	case api.COMMAND:
		return llm.TextMessage("system", describeCommand(FirstContent(message).JSON))
	case api.TOOL:
		// A stored tool response has no corresponding provider tool-call ID in
		// a later run's model prompt. Keep the text as conversation context.
		content := FirstContent(message)
		return llm.TextMessage("system", "Earlier tool result: "+api.Value(content.ToolText))
	case api.SUMMARY:
		return nil
	}

	var role string
	switch message.Sender {
	case api.USER:
		role = "user"
	case api.LLM:
		role = "assistant"
	case api.SYSTEM, api.ARTIFACT:
		role = "system"
	default:
		return nil
	}
	var texts []string
	var parts []any
	var hasImage bool
	for _, item := range api.Value(message.Contents) {
		content := ReadContent(item)
		if content.Image != "" && role == "user" {
			hasImage = true
			parts = append(parts, map[string]any{
				"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + content.Image, "detail": "high"},
			})
		}
		text := api.Value(content.Text)
		if text == "" && len(content.JSON) != 0 {
			text = describeJSON(content.JSON)
		}
		if text != "" {
			// Only answers contain our markers. A student may paste code
			// such as arr[src:dst].
			if stripMarkers && role == "assistant" {
				text = citation.StripSourceMarkers(text)
			}
			texts = append(texts, text)
			parts = append(parts, map[string]any{"type": "text", "text": text})
		}
	}
	if hasImage {
		return llm.Message{"role": role, "content": parts}
	}
	text := strings.Join(texts, "\n\n")
	if message.Sender == api.ARTIFACT {
		text = "Previous suggestion: " + text
	}
	return llm.TextMessage(role, text)
}
