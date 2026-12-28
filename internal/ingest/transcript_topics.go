package ingest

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

type runeSpan struct{ start, end int }

func (s *Service) splitTranscript(ctx context.Context, model llm.Role, group transcriptGroup) ([]api.TranscriptionSegmentDTO, error) {
	spans := make([]runeSpan, len(group.segments))
	var raw []rune
	for i, segment := range group.segments {
		if i > 0 {
			raw = append(raw, segmentSeparator)
		}
		spans[i].start = len(raw)
		raw = append(raw, []rune(segment.Text)...)
		spans[i].end = len(raw)
	}
	if len(raw) < 1200 {
		return []api.TranscriptionSegmentDTO{{
			StartTime: group.segments[0].StartTime, EndTime: group.segments[len(group.segments)-1].EndTime,
			Text: strings.ReplaceAll(string(raw), string(segmentSeparator), " "),
		}}, nil
	}

	sentences := sentenceSpans(raw)
	bounds, err := s.semanticBoundaries(ctx, model, raw, sentences)
	if err != nil {
		return nil, err
	}
	result := make([]api.TranscriptionSegmentDTO, 0, len(bounds))
	first := 0
	for _, end := range bounds {
		var parts []string
		for i := first; i < end; i++ {
			parts = append(parts, string(raw[sentences[i].start:sentences[i].end]))
		}
		text := strings.Join(parts, " ")
		text = strings.ReplaceAll(text, string(segmentSeparator), " ")
		text = strings.TrimSpace(strings.ReplaceAll(text, "  ", " "))
		// Track offsets in this slide group. A slide number may recur after
		// another slide, so a global character offset is not a video time.
		startIndex := segmentAt(spans, sentences[first].start)
		endIndex := segmentAt(spans, max(sentences[first].start, sentences[end-1].end-1))
		result = append(result, api.TranscriptionSegmentDTO{
			StartTime: group.segments[startIndex].StartTime, EndTime: group.segments[endIndex].EndTime, Text: text,
		})
		first = end
	}
	return result, nil
}

func segmentAt(spans []runeSpan, offset int) int {
	i, _ := slices.BinarySearchFunc(spans, offset, func(span runeSpan, index int) int {
		if span.end <= index {
			return -1
		}
		if span.start > index {
			return 1
		}
		return 0
	})
	return min(i, len(spans)-1)
}

func sentenceSpans(text []rune) []runeSpan {
	start := 0
	var spans []runeSpan
	for i := 1; i < len(text); i++ {
		prev := text[i-1]
		if (prev != '.' && prev != '?' && prev != '!') || !unicode.IsSpace(text[i]) {
			continue
		}
		spans = append(spans, runeSpan{start, i})
		for i < len(text) && unicode.IsSpace(text[i]) {
			i++
		}
		start = i
	}
	return append(spans, runeSpan{start, len(text)})
}

func (s *Service) semanticBoundaries(ctx context.Context, model llm.Role, raw []rune, sentences []runeSpan) ([]int, error) {
	switch len(sentences) {
	case 1:
		return []int{1}, nil
	case 2:
		return []int{1, 2}, nil
	}
	text := make([]string, len(sentences))
	for i, span := range sentences {
		text[i] = string(raw[span.start:span.end])
	}
	windows := make([]string, len(sentences))
	for i := range sentences {
		windows[i] = strings.Join(text[max(0, i-1):min(len(text), i+2)], " ")
	}
	var embeddings [][]float32
	const batch = 32
	for i := 0; i < len(windows); i += batch {
		vectors, err := s.models.Embed(ctx, model, windows[i:min(len(windows), i+batch)], false)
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
		distances[i] = 1 - cosine(embeddings[i], embeddings[i+1])
	}
	gradients := make([]float64, len(distances))
	last := len(distances) - 1
	gradients[0] = distances[1] - distances[0]
	gradients[last] = distances[last] - distances[last-1]
	for i := 1; i < last; i++ {
		gradients[i] = (distances[i+1] - distances[i-1]) / 2
	}
	ordered := slices.Clone(gradients)
	slices.Sort(ordered)
	rank := 0.6 * float64(last)
	threshold := ordered[int(rank)] + (ordered[int(math.Ceil(rank))]-ordered[int(rank)])*(rank-math.Floor(rank))

	var cuts []int
	start, length := 0, 0
	for i, gradient := range gradients {
		length += utf8.RuneCountInString(text[i])
		if gradient > threshold && length+i-start >= 512 {
			cuts = append(cuts, i+1)
			start, length = i+1, 0
		}
	}
	return append(cuts, len(sentences)), nil
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var product, aa, bb float64
	for i, value := range a {
		x, y := float64(value), float64(b[i])
		product += x * y
		aa += x * x
		bb += y * y
	}
	similarity := product / math.Sqrt(aa*bb)
	if math.IsNaN(similarity) || math.IsInf(similarity, 0) {
		return 0
	}
	return similarity
}
