package agent

// This file limits what the model has to read.

import "unicode/utf8"

// OutputBudget limits the size of the tool results in one answer. A model has a
// limited context, and a large repository file could fill it. Nil means no
// limit.
//
// The limits are in bytes. A token has at least one byte, so a result never has
// more tokens than bytes, and nothing has to be counted.
type OutputBudget struct {
	// MaxResult is the limit for one result.
	MaxResult int
	// Remaining is what is left for all further results. It becomes smaller
	// with each result.
	Remaining int
}

// shorten returns the part of a result that still fits, with a note for the
// model if something is missing. It cuts between characters.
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
