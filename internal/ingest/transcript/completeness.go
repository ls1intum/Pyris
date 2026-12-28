package transcript

import (
	"math"
	"strings"
	"unicode"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

func IsComplete(rows []vector.Hit, groups []Group, fingerprint *string) bool {
	if len(rows) == 0 {
		return len(groups) == 0
	}
	if len(groups) == 0 {
		return false
	}
	hasFingerprints := rows[0].Properties["content_fingerprint"] != nil
	runID := rows[0].Properties["ingestion_run_id"]
	rowsBySlide := make(map[int][]vector.Hit)
	for _, row := range rows {
		rowProperties := row.Properties
		page, ok := rowProperties["page_number"].(int)
		storedFingerprint := courseindex.Optional[string](rowProperties, "content_fingerprint")
		if !ok || rowProperties["ingestion_run_id"] != runID ||
			(hasFingerprints && !courseindex.EqualOptional(storedFingerprint, fingerprint)) || (!hasFingerprints && storedFingerprint != nil) {
			return false
		}
		rowsBySlide[page] = append(rowsBySlide[page], row)
	}
	if len(rowsBySlide) != len(groups) {
		return false
	}
	for _, group := range groups {
		rows := rowsBySlide[group.SlideNumber]
		if len(rows) == 0 || (!hasFingerprints && len(rows) != 1) || !textMatches(rows, group.Segments, !hasFingerprints) {
			return false
		}
	}
	return true
}

func textMatches(rows []vector.Hit, segments []api.TranscriptionSegmentDTO, checkTimes bool) bool {
	start, end := math.Inf(1), math.Inf(-1)
	var source strings.Builder
	for _, segment := range segments {
		source.WriteString(withoutSpaces(segment.Text))
	}
	chunkCounts := make(map[string]int, len(rows))
	for _, row := range rows {
		rowProperties := row.Properties
		segmentStart, hasStart := rowProperties["segment_start_time"].(float64)
		segmentEnd, hasEnd := rowProperties["segment_end_time"].(float64)
		text, hasText := rowProperties["segment_text"].(string)
		if !hasStart || !hasEnd || !hasText {
			return false
		}
		start, end = min(start, segmentStart), max(end, segmentEnd)
		chunkCounts[withoutSpaces(text)]++
	}
	// The Python service stored inexact times for a slide with several chunks.
	// A fingerprint already proves that such rows belong to this transcript.
	// Legacy transcription times can differ by sub-millisecond codec rounding.
	if checkTimes && math.Abs(start-segments[0].StartTime) > 0.0005 || checkTimes && math.Abs(end-segments[len(segments)-1].EndTime) > 0.0005 {
		return false
	}
	// Equal time ranges are valid when a semantic split falls within one
	// original segment. Verify content in source order without depending on
	// the otherwise arbitrary order of Weaviate rows with equal timestamps.
	remaining := source.String()
	for range rows {
		longestMatch := ""
		for text, count := range chunkCounts {
			if count > 0 && len(text) > len(longestMatch) && strings.HasPrefix(remaining, text) {
				longestMatch = text
			}
		}
		if longestMatch == "" && chunkCounts[""] == 0 {
			return false
		}
		chunkCounts[longestMatch]--
		remaining = remaining[len(longestMatch):]
	}
	return remaining == ""
}

func withoutSpaces(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == segmentSeparator {
			return -1
		}
		return r
	}, text)
}
