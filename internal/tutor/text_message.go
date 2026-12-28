package tutor

import "github.com/ls1intum/Pyris/internal/llm"

func textMessage(role, text string) llm.Message {
	return llm.Message{"role": role, "content": text}
}
