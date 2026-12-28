package agent

import "unicode/utf8"

type OutputBudget struct {
	MaxResult int
	Remaining int
}

func (b *OutputBudget) shorten(text string) string {
	if b == nil {
		return text
	}
	limit := min(b.MaxResult, b.Remaining)
	if len(text) <= limit {
		b.Remaining -= len(text)
		return text
	}
	if limit <= 0 {
		return "Output omitted: the tool output for this message has reached its size limit."
	}
	b.Remaining -= limit
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "\n[Output shortened: it was too long.]"
}
