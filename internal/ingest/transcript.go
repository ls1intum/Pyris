package ingest

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	transcriptPipeline = "transcription_ingestion_pipeline"
	billingTranscript  = "IRIS_VIDEO_TRANSCRIPTION_INGESTION"
	transcriptFailed   = "TRANSCRIPT_INGESTION_FAILED"
	segmentSeparator   = '\x19' // Python's "\31" separator.
)

var transcriptProperties = []string{
	"page_number", "content_fingerprint", "ingestion_run_id", "segment_text",
	"segment_start_time", "segment_end_time", "segment_summary", "language",
}

type transcriptPlan struct {
	sourcePlan
	language string
	groups   []transcriptGroup
}

type transcriptGroup struct {
	page     int
	segments []api.TranscriptionSegmentDTO
}

func transcriptGroups(transcript *api.TranscriptionDTO) []transcriptGroup {
	if transcript == nil {
		return nil
	}
	var groups []transcriptGroup
	groupIndex := make(map[int]int)
	for _, segment := range api.Value(transcript.Segments) {
		page := api.Value(segment.SlideNumber)
		i, exists := groupIndex[page]
		if !exists {
			i = len(groups)
			groupIndex[page] = i
			groups = append(groups, transcriptGroup{page: page})
		}
		groups[i].segments = append(groups[i].segments, segment)
	}
	return groups
}

func (s *Service) prepareTranscript(ctx context.Context, p *runProgress, key identity, req api.IngestionPipelineExecutionDto, runID string) (transcriptPlan, error) {
	unit := req.PyrisLectureUnit
	old, capped, err := s.ownedRows(ctx, vector.LectureTranscriptions, key, vector.Filter{}, s.scanLimit(), transcriptProperties...)
	if err != nil {
		return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not read the indexed transcript.", err)
	}
	if capped {
		return transcriptPlan{}, stableFailure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire transcript page range.", fmt.Errorf("transcript lookup reached its row limit"))
	}
	result := transcriptPlan{sourcePlan: sourcePlan{old: old}, groups: transcriptGroups(unit.Transcription)}
	if unit.Transcription != nil && unit.Transcription.Segments != nil {
		result.language = api.Value(unit.Transcription.Language)
		if result.language == "" {
			result.language = "en"
		}
	}
	if len(result.groups) == 0 {
		result.replaced = len(old) > 0
		return result, nil
	}
	if !api.Value(unit.ForceReingest) && unit.ContentFingerprint != nil &&
		completeTranscript(old, result.groups, unit.ContentFingerprint) {
		return result, nil
	}

	result.replaced = true
	embedModel := role(req.Settings, transcriptPipeline, "embedding")
	p.stage("transcript-chunking", 0, len(result.groups))
	for i, group := range result.groups {
		chunks, err := s.splitTranscript(ctx, embedModel, group)
		if err != nil {
			return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not split the lecture transcript.", err)
		}
		for _, chunk := range chunks {
			properties := key.ownedProperties()
			properties["page_number"] = group.page
			properties["language"] = result.language
			properties["segment_start_time"] = chunk.StartTime
			properties["segment_end_time"] = chunk.EndTime
			properties["segment_text"] = chunk.Text
			properties["content_fingerprint"] = unit.ContentFingerprint
			properties["ingestion_run_id"] = runID
			result.objects = append(result.objects, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
		p.stage("transcript-chunking", i+1, len(result.groups))
	}

	summaries, err := parallel(ctx, len(result.objects), s.cfg.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			text, _ := result.objects[i].Properties["segment_text"].(string)
			return s.summarize(ctx, p, role(req.Settings, transcriptPipeline, "chat"), billingTranscript,
				fmt.Sprintf(transcriptSummaryPrompt, api.Value(unit.LectureName), text))
		},
		func(done int) { p.stage("transcript-summaries", done, len(result.objects)) },
	)
	if err != nil {
		return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not summarize the lecture transcript.", err)
	}
	for i, summary := range summaries {
		result.objects[i].Properties["segment_summary"] = summary
	}
	if err := s.embedObjects(ctx, p, "transcript-embedding", embedModel, result.objects, "segment_text"); err != nil {
		return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not embed the lecture transcript.", err)
	}
	return result, nil
}

func completeTranscript(rows []vector.Hit, groups []transcriptGroup, fingerprint *string) bool {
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
		stamp := optionalProperty[string](p, "content_fingerprint")
		if !ok || p["ingestion_run_id"] != generation ||
			(known && !equalOptional(stamp, fingerprint)) || (!known && stamp != nil) {
			return false
		}
		byPage[page] = append(byPage[page], row)
	}
	if len(byPage) != len(groups) {
		return false
	}
	for _, group := range groups {
		rows := byPage[group.page]
		if len(rows) == 0 || (!known && len(rows) != 1) || !transcriptTextMatches(rows, group.segments, !known) {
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

func orderedTranscriptRows(rows []vector.Hit) {
	slices.SortStableFunc(rows, func(a, b vector.Hit) int {
		first, _ := a.Properties["segment_start_time"].(float64)
		second, _ := b.Properties["segment_start_time"].(float64)
		return cmp.Compare(first, second)
	})
}
