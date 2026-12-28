package transcript

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
)

const segmentSeparator = '\x19' // Python's "\31" separator.

type runeSpan struct {
	start int
	end   int
}

func (p *Preparer) splitByTopic(ctx context.Context, embeddingRole llm.Role, group Group) ([]api.TranscriptionSegmentDTO, error) {
	spans := make([]runeSpan, len(group.Segments))
	var characters []rune
	for i, segment := range group.Segments {
		if i > 0 {
			characters = append(characters, segmentSeparator)
		}
		spans[i].start = len(characters)
		characters = append(characters, []rune(segment.Text)...)
		spans[i].end = len(characters)
	}
	if len(characters) < 1200 {
		return []api.TranscriptionSegmentDTO{{
			StartTime: group.Segments[0].StartTime, EndTime: group.Segments[len(group.Segments)-1].EndTime,
			Text: strings.ReplaceAll(string(characters), string(segmentSeparator), " "),
		}}, nil
	}

	sentences := sentenceSpans(characters)
	boundaries, err := p.topicBoundaries(ctx, embeddingRole, characters, sentences)
	if err != nil {
		return nil, err
	}
	result := make([]api.TranscriptionSegmentDTO, 0, len(boundaries))
	firstSentence := 0
	for _, nextSentence := range boundaries {
		var sentenceTexts []string
		for i := firstSentence; i < nextSentence; i++ {
			sentenceTexts = append(sentenceTexts, string(characters[sentences[i].start:sentences[i].end]))
		}
		text := strings.Join(sentenceTexts, " ")
		text = strings.ReplaceAll(text, string(segmentSeparator), " ")
		text = strings.TrimSpace(strings.ReplaceAll(text, "  ", " "))
		// Track offsets in this slide group. A slide number may recur after
		// another slide, so a global character offset is not a video time.
		startIndex := segmentAt(spans, sentences[firstSentence].start)
		endIndex := segmentAt(spans, max(sentences[firstSentence].start, sentences[nextSentence-1].end-1))
		result = append(result, api.TranscriptionSegmentDTO{
			StartTime: group.Segments[startIndex].StartTime, EndTime: group.Segments[endIndex].EndTime, Text: text,
		})
		firstSentence = nextSentence
	}
	return result, nil
}

func segmentAt(spans []runeSpan, offset int) int {
	i, _ := slices.BinarySearchFunc(spans, offset, func(span runeSpan, wanted int) int {
		if span.end <= wanted {
			return -1
		}
		if span.start > wanted {
			return 1
		}
		return 0
	})
	return min(i, len(spans)-1)
}

func sentenceSpans(characters []rune) []runeSpan {
	start := 0
	var spans []runeSpan
	for i := 1; i < len(characters); i++ {
		previous := characters[i-1]
		if (previous != '.' && previous != '?' && previous != '!') || !unicode.IsSpace(characters[i]) {
			continue
		}
		spans = append(spans, runeSpan{start, i})
		for i < len(characters) && unicode.IsSpace(characters[i]) {
			i++
		}
		start = i
	}
	return append(spans, runeSpan{start, len(characters)})
}

func (p *Preparer) topicBoundaries(ctx context.Context, embeddingRole llm.Role, characters []rune, sentences []runeSpan) ([]int, error) {
	switch len(sentences) {
	case 1:
		return []int{1}, nil
	case 2:
		return []int{1, 2}, nil
	}
	sentenceTexts := make([]string, len(sentences))
	for i, span := range sentences {
		sentenceTexts[i] = string(characters[span.start:span.end])
	}
	windows := make([]string, len(sentences))
	for i := range sentences {
		windows[i] = strings.Join(sentenceTexts[max(0, i-1):min(len(sentenceTexts), i+2)], " ")
	}
	var embeddings [][]float32
	const batch = 32
	for i := 0; i < len(windows); i += batch {
		vectors, err := p.Models.Embed(ctx, embeddingRole, windows[i:min(len(windows), i+batch)], false)
		if err != nil {
			return nil, err
		}
		embeddings = append(embeddings, vectors...)
	}
	if len(embeddings) != len(sentences) {
		return nil, fmt.Errorf("semantic embedding returned %d vectors for %d sentences", len(embeddings), len(sentences))
	}
	distances := make([]float64, len(sentences)-1)
	for i := range distances {
		distances[i] = 1 - cosineSimilarity(embeddings[i], embeddings[i+1])
	}
	gradients := make([]float64, len(distances))
	lastIndex := len(distances) - 1
	gradients[0] = distances[1] - distances[0]
	gradients[lastIndex] = distances[lastIndex] - distances[lastIndex-1]
	for i := 1; i < lastIndex; i++ {
		gradients[i] = (distances[i+1] - distances[i-1]) / 2
	}
	sortedGradients := slices.Clone(gradients)
	slices.Sort(sortedGradients)
	rank := 0.6 * float64(lastIndex)
	threshold := sortedGradients[int(rank)] + (sortedGradients[int(math.Ceil(rank))]-sortedGradients[int(rank)])*(rank-math.Floor(rank))

	var boundaries []int
	sectionStart, sectionLength := 0, 0
	for i, gradient := range gradients {
		sectionLength += utf8.RuneCountInString(sentenceTexts[i])
		if gradient > threshold && sectionLength+i-sectionStart >= 512 {
			boundaries = append(boundaries, i+1)
			sectionStart, sectionLength = i+1, 0
		}
	}
	return append(boundaries, len(sentences)), nil
}

func cosineSimilarity(first, second []float32) float64 {
	if len(first) != len(second) {
		return 0
	}
	var product, firstSquares, secondSquares float64
	for i, value := range first {
		firstValue, secondValue := float64(value), float64(second[i])
		product += firstValue * secondValue
		firstSquares += firstValue * firstValue
		secondSquares += secondValue * secondValue
	}
	similarity := product / math.Sqrt(firstSquares*secondSquares)
	if math.IsNaN(similarity) || math.IsInf(similarity, 0) {
		return 0
	}
	return similarity
}
