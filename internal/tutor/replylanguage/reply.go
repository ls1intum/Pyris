package replylanguage

// This file decides which text shows the language.

// Turn is one message of a conversation.
type Turn struct {
	// Role is "USER", "ASSISTANT" or another sender, which is ignored.
	Role string `json:"role"`
	Text string `json:"text"`
}

// Of returns the language of an answer that has just been written. question is
// the message before it. history is the conversation until then, and setting
// the language code that the user has set.
func Of(answer, question string, history []Turn, setting string) string {
	if language := ofTurn(answer, question); language != "" {
		return language
	}
	return Previous(history, setting)
}

// Previous returns the language of the last answer in history whose language is
// clear.
func Previous(history []Turn, setting string) string {
	questionIndex := len(history) - 1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != "ASSISTANT" {
			continue
		}
		questionIndex = min(questionIndex, i-1)
		for questionIndex >= 0 && history[questionIndex].Role != "USER" {
			questionIndex--
		}
		var question string
		if questionIndex >= 0 {
			question = history[questionIndex].Text
		}
		if language := ofTurn(history[i].Text, question); language != "" {
			return language
		}
	}
	return settingName(setting)
}

// ofTurn returns the language of one answer, or an empty string if it is not
// clear. A short answer is examined together with its question.
func ofTurn(answer, question string) string {
	if language := detectName(answer); language != "" {
		return language
	}
	if answer != "" && question != "" {
		return detectName(question + "\n" + answer)
	}
	return ""
}
