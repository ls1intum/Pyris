package transcript

import (
	"math"
	"strings"
	"unicode"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

func Complete(rows []vector.Hit, groups []Group, fingerprint *string) bool {
	if len(rows) == 0 {
		return len(groups) == 0
	}
	if len(groups) == 0 {
		return false
	}
	known := rows[0].Properties["content_fingerprint"] != nil
	generation := rows[0].Properties["ingestion_run_id"]
	byPage := make(map[int][]vector.Hit)
	for _, row := range rows {
		p := row.Properties
		page, ok := p["page_number"].(int)
		stamp := courseindex.Optional[string](p, "content_fingerprint")
		if !ok || p["ingestion_run_id"] != generation ||
			(known && !courseindex.EqualOptional(stamp, fingerprint)) || (!known && stamp != nil) {
			return false
		}
		byPage[page] = append(byPage[page], row)
	}
	if len(byPage) != len(groups) {
		return false
	}
	for _, group := range groups {
		rows := byPage[group.Slide]
		if len(rows) == 0 || (!known && len(rows) != 1) || !transcriptTextMatches(rows, group.Segments, !known) {
			return false
		}
	}
	return true
}

func transcriptTextMatches(rows []vector.Hit, expected []api.TranscriptionSegmentDTO, checkTimes bool) bool {
	start, end := math.Inf(1), math.Inf(-1)
	var source strings.Builder
	for _, segment := range expected {
		source.WriteString(comparableText(segment.Text))
	}
	chunks := make(map[string]int, len(rows))
	for _, row := range rows {
		p := row.Properties
		a, hasStart := p["segment_start_time"].(float64)
		b, hasEnd := p["segment_end_time"].(float64)
		text, hasText := p["segment_text"].(string)
		if !hasStart || !hasEnd || !hasText {
			return false
		}
		start, end = min(start, a), max(end, b)
		chunks[comparableText(text)]++
	}
	// The Python service stored inexact times for a slide with several chunks.
	// A fingerprint already proves that such rows belong to this transcript.
	// Legacy transcription times can differ by sub-millisecond codec rounding.
	if checkTimes && math.Abs(start-expected[0].StartTime) > 0.0005 || checkTimes && math.Abs(end-expected[len(expected)-1].EndTime) > 0.0005 {
		return false
	}
	// Equal time ranges are valid when a semantic split falls within one
	// original segment. Verify content in source order without depending on
	// the otherwise arbitrary order of Weaviate rows with equal timestamps.
	remaining := source.String()
	for range rows {
		match := ""
		for text, count := range chunks {
			if count > 0 && len(text) > len(match) && strings.HasPrefix(remaining, text) {
				match = text
			}
		}
		if match == "" && chunks[""] == 0 {
			return false
		}
		chunks[match]--
		remaining = remaining[len(match):]
	}
	return remaining == ""
}

func comparableText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == segmentSeparator {
			return -1
		}
		return r
	}, text)
}
