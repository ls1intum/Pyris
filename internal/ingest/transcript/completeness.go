package transcript

// This file compares stored rows with a transcript.

import (
	"math"
	"strings"
	"unicode"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

// IsComplete reports whether rows contain exactly the transcript in groups.
// They must come from one run and have the fingerprint.
//
// Rows that were written before fingerprints existed are accepted if each slide
// has one row with the same text and the same times. Longer slides of that time
// have wrong times and are written again.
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

// textMatches reports whether rows contain the text of segments without a gap.
// If checkTimes is true, the first start and the last end are compared as well.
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
	// Other old times can differ by a fraction of a millisecond, because the
	// audio format rounds them.
	if checkTimes && math.Abs(start-segments[0].StartTime) > 0.0005 || checkTimes && math.Abs(end-segments[len(segments)-1].EndTime) > 0.0005 {
		return false
	}
	// Chunks can have the same times if a segment was cut in the middle, and the
	// database returns them in any order. The order is therefore found by the
	// text: the longest chunk with which the rest begins comes next.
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

// withoutSpaces removes all space, because it differs between the source and
// the chunks.
func withoutSpaces(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == segmentSeparator {
			return -1
		}
		return r
	}, text)
}
