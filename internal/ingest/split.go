package ingest

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	slideBullets   = regexp.MustCompile(`(?m)^[\t\r\f\p{Zs}]*[\x{0095}•‣⁃ㅤ⁌⁍∙○●◘◦☙❥❧⦾⦿–·․*\-][\t\r\f\p{Zs}]*`)
	langCode       = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)
	slideSplitters = []string{"\n\n", "\n", " ", ""}
)

func cleanSlideText(text string) string {
	return strings.Join(strings.Fields(slideBullets.ReplaceAllString(text, "")), " ")
}

func normalizedLanguage(text string) string {
	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(text), ".")))
	if langCode.MatchString(cleaned) {
		return cleaned
	}
	switch cleaned {
	case "english", "englisch":
		return "en"
	case "german", "deutsch":
		return "de"
	default:
		return ""
	}
}

// splitText matches LangChain's RecursiveCharacterTextSplitter with separators
// kept at the start of the next piece, overlap measured in Unicode code points,
// and surrounding whitespace removed from emitted chunks.
func splitText(text string, size, overlap int, separators []string) []string {
	var sep string
	var finer []string
	for i, candidate := range separators {
		if candidate == "" || strings.Contains(text, candidate) {
			sep = candidate
			finer = separators[i+1:]
			break
		}
	}
	pieces := splitBefore(text, sep)
	var chunks []string
	var fitting []string
	for _, piece := range pieces {
		if utf8.RuneCountInString(piece) < size {
			fitting = append(fitting, piece)
			continue
		}
		chunks = append(chunks, mergeSplits(fitting, size, overlap)...)
		fitting = fitting[:0]
		if len(finer) == 0 {
			chunks = append(chunks, piece)
		} else {
			chunks = append(chunks, splitText(piece, size, overlap, finer)...)
		}
	}
	return append(chunks, mergeSplits(fitting, size, overlap)...)
}

func splitBefore(text, sep string) []string {
	if sep == "" {
		return strings.Split(text, "")
	}
	var pieces []string
	start := 0
	for next := strings.Index(text, sep); next >= 0; {
		if next > start {
			pieces = append(pieces, text[start:next])
		}
		start = next
		remainder := next + len(sep)
		relative := strings.Index(text[remainder:], sep)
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

func mergeSplits(pieces []string, size, overlap int) []string {
	var result []string
	total, start := 0, 0
	for i, piece := range pieces {
		length := utf8.RuneCountInString(piece)
		if total+length > size && start < i {
			result = addChunk(result, pieces[start:i])
			for start < i && (total > overlap || total+length > size) {
				total -= utf8.RuneCountInString(pieces[start])
				start++
			}
		}
		total += length
	}
	return addChunk(result, pieces[start:])
}

func addChunk(chunks, pieces []string) []string {
	if text := strings.TrimSpace(strings.Join(pieces, "")); text != "" {
		return append(chunks, text)
	}
	return chunks
}

func reconcileDisplayNumbers(raw []int) []int {
	read := make([]int, 0, len(raw))
	counts := make(map[int]int)
	var offsets []int
	for i, number := range raw {
		if number <= 0 {
			continue
		}
		read = append(read, i)
		offset := number - i - 1
		if counts[offset] == 0 {
			offsets = append(offsets, offset)
		}
		counts[offset]++
	}
	offset, count := 0, 0
	for _, candidate := range offsets {
		if counts[candidate] > count {
			offset, count = candidate, counts[candidate]
		}
	}
	result := make([]int, len(raw))
	for i, number := range raw {
		switch {
		case count*2 > len(read):
			snapped := i + 1 + offset
			if snapped <= 0 {
				snapped = -1
			}
			result[i] = snapped
		case number > 0:
			result[i] = number
		default:
			position, _ := slices.BinarySearch(read, i)
			replacement := i + 1 + offset
			if position > 0 && position < len(read) {
				left, right := read[position-1], read[position]
				if raw[right]-raw[left] == right-left {
					replacement = raw[left] + i - left
				}
			}
			if replacement <= 0 {
				replacement = i + 1
			}
			result[i] = replacement
		}
	}
	return result
}

func readableFraction(text string) float64 {
	var count, letters int
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		count++
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			letters++
		}
	}
	if count == 0 {
		return 0
	}
	return float64(letters) / float64(count)
}
