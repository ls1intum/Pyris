package tutor

import "unicode/utf8"

type toolOutputBudget struct {
	maxResult int
	remaining int
}

func (b *toolOutputBudget) cap(text string) string {
	if b == nil {
		return text
	}
	limit := min(b.maxResult, b.remaining)
	if len(text) <= limit {
		b.remaining -= len(text)
		return text
	}
	if limit <= 0 {
		return "Output omitted: the tool output for this message has reached its size limit."
	}
	b.remaining -= limit
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "\n[Output shortened: it was too long.]"
}
