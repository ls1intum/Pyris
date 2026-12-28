package llm

func ImageMessage(text, encoded string) Message {
	image := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + encoded, "detail": "high"}}
	if text == "" {
		return Message{"role": "user", "content": []any{image}}
	}
	return Message{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}, image}}
}

func TextMessage(role, text string) Message {
	return Message{"role": role, "content": text}
}
