package summary

import (
	"slices"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/transcript"
	"github.com/ls1intum/Pyris/internal/vector"
)

func canReuseSummary(previous vector.Hit, pdf slides.Plan, transcript transcript.Plan, summary Plan, expected *string) bool {
	if previous.ID == "" || expected == nil || *expected == "" ||
		!Complete(summary.Segments.Stored, summary, expected, pdf.DisplayNumbers) || slices.ContainsFunc(summary.Segments.Stored, hasNoSummary) {
		return false
	}
	stored := courseindex.Optional[string](previous.Properties, "content_fingerprint")
	if stored != nil {
		return *stored == *expected
	}

	// An unstamped unit summary can be adopted only if no source row it
	// summarized was replaced by a run that did not finish its unit summary.
	return allUnstamped(pdf.Stored, "ingestion_run_id") &&
		allUnstamped(transcript.Stored, "ingestion_run_id") &&
		allUnstamped(summary.Segments.Stored, "content_fingerprint")
}

func allUnstamped(rows []vector.Hit, field string) bool {
	for _, row := range rows {
		if row.Properties[field] != nil {
			return false
		}
	}
	return true
}

func Complete(rows []vector.Hit, summary Plan, stamp *string, display []int) bool {
	if len(rows) != summary.maxPage-summary.minPage+1 {
		return false
	}
	found := make(map[int]bool, len(rows))
	for _, row := range rows {
		page, ok := row.Properties["page_number"].(int)
		if !ok || page < summary.minPage || page > summary.maxPage || found[page] {
			return false
		}
		if stored := courseindex.Optional[string](row.Properties, "content_fingerprint"); stored != nil && stamp != nil && *stored != *stamp {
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
