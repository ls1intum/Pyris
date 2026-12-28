package tutor

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
)

const recentHistoryLimit = 15

func historyWithoutSummaries(history []api.PyrisMessage) []api.PyrisMessage {
	out := make([]api.PyrisMessage, 0, len(history))
	for _, message := range history {
		if message.Sender != api.SUMMARY {
			out = append(out, message)
		}
	}
	return out
}

func filterHistory(history []api.PyrisMessage) []api.PyrisMessage {
	out := make([]api.PyrisMessage, 0, len(history))
	for _, message := range history {
		content := firstContent(message)
		if content.Text != nil && strings.TrimSpace(*content.Text) != "" ||
			len(content.JSON) != 0 || content.Image != "" || content.ToolText != nil {
			out = append(out, message)
		}
	}
	return out
}

func recentHistory(history []api.PyrisMessage) []api.PyrisMessage {
	return history[max(0, len(history)-recentHistoryLimit):]
}

func latestUserText(history []api.PyrisMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Sender == api.USER {
			return api.Value(firstContent(history[i]).Text)
		}
	}
	return ""
}

func languageTurns(history []api.PyrisMessage) []languageTurn {
	turns := make([]languageTurn, 0, len(history))
	for _, message := range history {
		role := string(message.Sender)
		if message.Sender == api.LLM {
			role = "ASSISTANT"
		}
		var texts []string
		for _, content := range api.Value(message.Contents) {
			if text := readContent(content).Text; text != nil {
				texts = append(texts, *text)
			}
		}
		turns = append(turns, languageTurn{Role: role, Text: strings.Join(texts, " ")})
	}
	return turns
}
