package replylanguage

type Turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func Of(answer, question string, history []Turn, setting string) string {
	if language := ofTurn(answer, question); language != "" {
		return language
	}
	return Previous(history, setting)
}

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

func ofTurn(answer, question string) string {
	if language := detectName(answer); language != "" {
		return language
	}
	if answer != "" && question != "" {
		return detectName(question + "\n" + answer)
	}
	return ""
}
