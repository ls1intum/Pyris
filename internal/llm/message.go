package llm

// This file builds messages.

// ImageMessage returns a user message with a JPEG image. encoded is the image
// in base64. The text is left out if it is empty, because providers refuse an
// empty text part.
func ImageMessage(text, encoded string) Message {
	image := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + encoded, "detail": "high"}}
	if text == "" {
		return Message{"role": "user", "content": []any{image}}
	}
	return Message{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}, image}}
}

// TextMessage returns a message of the role "system", "user" or "assistant".
func TextMessage(role, text string) Message {
	return Message{"role": role, "content": text}
}
