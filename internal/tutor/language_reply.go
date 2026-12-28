package tutor

type languageTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func replyLanguage(answer, latestUser string, history []languageTurn, setting string) string {
	if language := turnLanguage(answer, latestUser); language != "" {
		return language
	}
	return previousReplyLanguage(history, setting)
}

func previousReplyLanguage(history []languageTurn, setting string) string {
	previousUser := len(history) - 1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != "ASSISTANT" {
			continue
		}
		previousUser = min(previousUser, i-1)
		for previousUser >= 0 && history[previousUser].Role != "USER" {
			previousUser--
		}
		var userText string
		if previousUser >= 0 {
			userText = history[previousUser].Text
		}
		if language := turnLanguage(history[i].Text, userText); language != "" {
			return language
		}
	}
	return artemisLanguageName(setting)
}

func turnLanguage(answer, latestUser string) string {
	if language := detectLanguageName(answer); language != "" {
		return language
	}
	if answer != "" && latestUser != "" {
		return detectLanguageName(latestUser + "\n" + answer)
	}
	return ""
}
