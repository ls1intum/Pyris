package ingest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

const billingSummary = "IRIS_LECTURE_SUMMARY_PIPELINE"

var segmentProperties = []string{"page_number", "display_page_number", "content_fingerprint", "segment_summary", "hidden_until"}

type unitSummary struct {
	segments sourcePlan
	text     string
	vector   []float32
	minPage  int
	maxPage  int
}

func (s *Service) prepareSummaries(ctx context.Context, p *runProgress, key identity, req api.IngestionPipelineExecutionDto, pdf pdfPlan, transcript transcriptPlan, previous vector.Hit) (unitSummary, error) {
	out := unitSummary{}
	unit := req.PyrisLectureUnit
	switch {
	case pdf.present:
		out.minPage, out.maxPage = 1, len(pdf.display)
	case len(transcript.groups) != 0:
		out.minPage, out.maxPage = transcript.groups[0].page, transcript.groups[0].page
		for _, group := range transcript.groups {
			out.minPage, out.maxPage = min(out.minPage, group.page), max(out.maxPage, group.page)
		}
	default:
		return out, stableFailure(ctx, "NO_INGESTIBLE_CONTENT", "The lecture unit has neither PDF pages nor transcript segments.", fmt.Errorf("lecture unit %d has no content", key.unitID))
	}
	// The range includes gaps for transcript-only units, as in the stored
	// lecture records. A malformed printed number must not expand it beyond
	// the same row limit that bounds the ingestion audit.
	span := uint64(out.maxPage) - uint64(out.minPage) + 1
	if span == 0 || span >= uint64(s.scanLimit()) {
		return out, stableFailure(ctx, "PAGE_RANGE_FETCH_CAPPED", "The lecture unit's slide range is too large to verify.", fmt.Errorf("lecture unit %d: page range %d..%d", key.unitID, out.minPage, out.maxPage))
	}
	old, capped, err := s.ownedRows(ctx, vector.LectureUnitSegments, key, vector.Filter{}, s.scanLimit(), segmentProperties...)
	if err != nil {
		return out, stableFailure(ctx, auditFailed, "Could not read the indexed slide summaries.", err)
	}
	if capped {
		return out, stableFailure(ctx, auditFailed, "Could not verify the indexed slide summaries.", fmt.Errorf("segment lookup reached the row limit"))
	}
	out.segments.old = old

	if !pdf.replaced && !transcript.replaced && canReuseSummary(previous, pdf, transcript, out, unit.ContentFingerprint) {
		stored, err := s.db.Get(ctx, vector.LectureUnits, previous.ID)
		if err != nil {
			return out, stableFailure(ctx, auditFailed, "Could not read the indexed lecture unit.", err)
		}
		summary, _ := stored.Properties["lecture_unit_summary"].(string)
		embedding := stored.Vectors["default"]
		if len(embedding) == 0 {
			embedding = stored.Vector
		}
		if summary != "" && len(embedding) != 0 {
			out.text, out.vector = summary, embedding
			return out, nil
		}
	}

	chunksByPage := rowsByPage(pdf.inputs())
	transcriptByPage := rowsByPage(transcript.inputs())
	for _, rows := range transcriptByPage {
		orderedTranscriptRows(rows)
	}
	lecture, course := api.Value(unit.LectureName), api.Value(unit.CourseName)
	count := int(span)
	summaries, err := parallel(ctx, count, s.cfg.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			page := out.minPage + i
			display := page
			if pdf.present {
				display = pdf.display[page-1]
			}
			slides := rowText(chunksByPage[page], "page_text_content")
			spoken := ""
			if !pdf.present || display > 0 {
				spoken = rowText(transcriptByPage[display], "segment_text")
			}
			return s.summarize(ctx, p, role(req.Settings, "lecture_unit_segment_summary_pipeline", "chat"), billingSummary,
				fmt.Sprintf(segmentSummaryPrompt, lecture, course, spoken, slides))
		},
		func(done int) { p.stage("segment-summaries", done, count) },
	)
	if err != nil {
		return out, stableFailure(ctx, writeFailed, "Could not summarize the lecture slides.", err)
	}

	out.segments.replaced = true
	for i, summary := range summaries {
		page := out.minPage + i
		display := page
		if pdf.present {
			display = pdf.display[page-1]
		}
		properties := key.ownedProperties()
		properties["page_number"] = page
		properties["display_page_number"] = display
		properties["segment_summary"] = summary
		properties["content_fingerprint"] = unit.ContentFingerprint
		out.segments.objects = append(out.segments.objects, vector.Object{ID: segmentUUID(key, page), Properties: properties})
	}
	embedRole := role(req.Settings, "lecture_unit_segment_summary_pipeline", "embedding")
	// The Python segment pipeline always resolves this role against the remote
	// embedding preset. Keep query and stored vector dimensions consistent.
	embedRole.Local = false
	if err := s.embedObjects(ctx, nil, "", embedRole, out.segments.objects, "segment_summary"); err != nil {
		return out, stableFailure(ctx, writeFailed, "Could not embed the lecture slide summaries.", err)
	}

	out.text, err = s.summarize(ctx, p, role(req.Settings, "lecture_unit_summary_pipeline", "chat"), billingSummary,
		fmt.Sprintf(unitSummaryPrompt, lecture, course, strings.Join(summaries, "\n")+"\n"))
	if err != nil {
		return out, stableFailure(ctx, writeFailed, "Could not summarize the lecture unit.", err)
	}
	properties := map[string]any{"lecture_unit_summary": out.text}
	prepared := []vector.Object{{Properties: properties}}
	if err := s.embedObjects(ctx, nil, "", role(req.Settings, "lecture_unit_pipeline", "embedding"), prepared, "lecture_unit_summary"); err != nil {
		return out, stableFailure(ctx, writeFailed, "Could not embed the lecture unit summary.", err)
	}
	out.vector = prepared[0].Vector
	return out, nil
}

func rowsByPage(rows []vector.Hit) map[int][]vector.Hit {
	grouped := make(map[int][]vector.Hit)
	for _, row := range rows {
		if page, ok := row.Properties["page_number"].(int); ok {
			grouped[page] = append(grouped[page], row)
		}
	}
	return grouped
}

func rowText(rows []vector.Hit, field string) string {
	var result strings.Builder
	for _, row := range rows {
		if text, ok := row.Properties[field].(string); ok {
			result.WriteString(text)
			result.WriteByte('\n')
		}
	}
	return result.String()
}

func canReuseSummary(previous vector.Hit, pdf pdfPlan, transcript transcriptPlan, summary unitSummary, expected *string) bool {
	if previous.ID == "" || expected == nil || *expected == "" ||
		!completeSegments(summary.segments.old, summary, expected, pdf.display) || slices.ContainsFunc(summary.segments.old, hasNoSummary) {
		return false
	}
	stored := optionalProperty[string](previous.Properties, "content_fingerprint")
	if stored != nil {
		return *stored == *expected
	}

	// An unstamped unit summary can be adopted only if no source row it
	// summarized was replaced by a run that did not finish its unit summary.
	return allUnstamped(pdf.old, "ingestion_run_id") &&
		allUnstamped(transcript.old, "ingestion_run_id") &&
		allUnstamped(summary.segments.old, "content_fingerprint")
}

func allUnstamped(rows []vector.Hit, field string) bool {
	for _, row := range rows {
		if row.Properties[field] != nil {
			return false
		}
	}
	return true
}

func completeSegments(rows []vector.Hit, summary unitSummary, stamp *string, display []int) bool {
	if len(rows) != summary.maxPage-summary.minPage+1 {
		return false
	}
	found := make(map[int]bool, len(rows))
	for _, row := range rows {
		page, ok := row.Properties["page_number"].(int)
		if !ok || page < summary.minPage || page > summary.maxPage || found[page] {
			return false
		}
		if stored := optionalProperty[string](row.Properties, "content_fingerprint"); stored != nil && stamp != nil && *stored != *stamp {
			return false
		}
		if len(display) > 0 {
			// Null numbers occur on pre-display-page segment rows and are
			// tolerated for legacy adoption. New writes always stamp them.
			if number, ok := row.Properties["display_page_number"].(int); ok && number != display[page-1] {
				return false
			}
		}
		found[page] = true
	}
	return true
}

func hasNoSummary(row vector.Hit) bool {
	text, _ := row.Properties["segment_summary"].(string)
	return text == ""
}

func segmentUUID(key identity, page int) string {
	// weaviate.util.generate_uuid5 uses the repr of the ordered Python dict
	// under the DNS namespace. Keep the same IDs for segments from Python.
	name := fmt.Sprintf("{'base_url': %s, 'course_id': %d, 'lecture_id': %d, 'lecture_unit_id': %d, 'page_number': %d}",
		pythonString(key.baseURL), key.courseID, key.lectureID, key.unitID, page)
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(name)).String()
}

func pythonString(text string) string {
	quote := '\''
	if strings.ContainsRune(text, '\'') && !strings.ContainsRune(text, '"') {
		quote = '"'
	}
	var representation strings.Builder
	representation.WriteRune(quote)
	for _, r := range text {
		switch {
		case r == quote || r == '\\':
			representation.WriteByte('\\')
			representation.WriteRune(r)
		case r == '\t':
			representation.WriteString(`\t`)
		case r == '\r':
			representation.WriteString(`\r`)
		case r == '\n':
			representation.WriteString(`\n`)
		case unicode.IsPrint(r):
			representation.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&representation, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&representation, `\u%04x`, r)
		default:
			fmt.Fprintf(&representation, `\U%08x`, r)
		}
	}
	representation.WriteRune(quote)
	return representation.String()
}
