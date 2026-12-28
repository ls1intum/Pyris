package conversation

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/replylanguage"
)

const recentHistoryLimit = 15

func WithoutSummaries(history []api.PyrisMessage) []api.PyrisMessage {
	kept := make([]api.PyrisMessage, 0, len(history))
	for _, message := range history {
		if message.Sender != api.SUMMARY {
			kept = append(kept, message)
		}
	}
	return kept
}

func WithContent(history []api.PyrisMessage) []api.PyrisMessage {
	kept := make([]api.PyrisMessage, 0, len(history))
	for _, message := range history {
		content := FirstContent(message)
		if content.Text != nil && strings.TrimSpace(*content.Text) != "" ||
			len(content.JSON) != 0 || content.Image != "" || content.ToolText != nil {
			kept = append(kept, message)
		}
	}
	return kept
}

func Recent(history []api.PyrisMessage) []api.PyrisMessage {
	return history[max(0, len(history)-recentHistoryLimit):]
}

func LatestUserText(history []api.PyrisMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Sender == api.USER {
			return api.Value(FirstContent(history[i]).Text)
		}
	}
	return ""
}

func LanguageTurns(history []api.PyrisMessage) []replylanguage.Turn {
	turns := make([]replylanguage.Turn, 0, len(history))
	for _, message := range history {
		role := string(message.Sender)
		if message.Sender == api.LLM {
			role = "ASSISTANT"
		}
		var texts []string
		for _, content := range api.Value(message.Contents) {
			if text := ReadContent(content).Text; text != nil {
				texts = append(texts, *text)
			}
		}
		turns = append(turns, replylanguage.Turn{Role: role, Text: strings.Join(texts, " ")})
	}
	return turns
}
