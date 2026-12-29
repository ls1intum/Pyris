package slides

// This file cuts the text of a slide into chunks.

import (
	"strings"
	"unicode/utf8"
)

// slideSeparators are the places where a text is cut, the best first: a
// paragraph, a line, a word, and any character.
var slideSeparators = []string{"\n\n", "\n", " ", ""}

// splitText cuts text into chunks of at most size characters. Two chunks share
// up to overlap characters, so that a sentence at the border is found.
//
// The result is the same as that of the RecursiveCharacterTextSplitter of
// LangChain, which created the rows of the Python service. The separators stay
// at the beginning of the next piece, and surrounding space is removed.
func splitText(text string, size, overlap int, separators []string) []string {
	var separator string
	var finer []string
	for i, candidate := range separators {
		if candidate == "" || strings.Contains(text, candidate) {
			separator = candidate
			finer = separators[i+1:]
			break
		}
	}
	pieces := splitBefore(text, separator)
	var chunks []string
	var fitting []string
	for _, piece := range pieces {
		if utf8.RuneCountInString(piece) < size {
			fitting = append(fitting, piece)
			continue
		}
		chunks = append(chunks, mergePieces(fitting, size, overlap)...)
		fitting = fitting[:0]
		if len(finer) == 0 {
			chunks = append(chunks, piece)
		} else {
			chunks = append(chunks, splitText(piece, size, overlap, finer)...)
		}
	}
	return append(chunks, mergePieces(fitting, size, overlap)...)
}

// splitBefore cuts text before every separator, so nothing is lost. An empty
// separator cuts between all characters.
func splitBefore(text, separator string) []string {
	if separator == "" {
		return strings.Split(text, "")
	}
	var pieces []string
	start := 0
	for next := strings.Index(text, separator); next >= 0; {
		if next > start {
			pieces = append(pieces, text[start:next])
		}
		start = next
		remainder := next + len(separator)
		relative := strings.Index(text[remainder:], separator)
		if relative < 0 {
			break
		}
		next = remainder + relative
	}
	if start < len(text) {
		pieces = append(pieces, text[start:])
	}
	return pieces
}

// mergePieces joins small pieces to chunks that are as large as allowed. Each
// chunk begins with the last pieces of the one before, up to overlap
// characters.
func mergePieces(pieces []string, size, overlap int) []string {
	var result []string
	total, start := 0, 0
	for i, piece := range pieces {
		length := utf8.RuneCountInString(piece)
		if total+length > size && start < i {
			result = appendChunk(result, pieces[start:i])
			for start < i && (total > overlap || total+length > size) {
				total -= utf8.RuneCountInString(pieces[start])
				start++
			}
		}
		total += length
	}
	return appendChunk(result, pieces[start:])
}

// appendChunk joins the pieces and appends the text, unless it is empty.
func appendChunk(chunks, pieces []string) []string {
	if text := strings.TrimSpace(strings.Join(pieces, "")); text != "" {
		return append(chunks, text)
	}
	return chunks
}
