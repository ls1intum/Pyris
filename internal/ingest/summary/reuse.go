package summary

import (
	"slices"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/transcript"
	"github.com/ls1intum/Pyris/internal/vector"
)

func canReuseSummary(storedUnit vector.Hit, slidePlan slides.Plan, transcriptPlan transcript.Plan, plan Plan, fingerprint *string) bool {
	if storedUnit.ID == "" || fingerprint == nil || *fingerprint == "" ||
		!IsComplete(plan.Segments.Stored, plan, fingerprint, slidePlan.DisplayNumbers) || slices.ContainsFunc(plan.Segments.Stored, hasNoSummary) {
		return false
	}
	storedFingerprint := courseindex.Optional[string](storedUnit.Properties, "content_fingerprint")
	if storedFingerprint != nil {
		return *storedFingerprint == *fingerprint
	}

	// An unstamped unit summary can be adopted only if no source row it
	// summarized was replaced by a run that did not finish its unit summary.
	return allWithout(slidePlan.Stored, "ingestion_run_id") &&
		allWithout(transcriptPlan.Stored, "ingestion_run_id") &&
		allWithout(plan.Segments.Stored, "content_fingerprint")
}

func allWithout(rows []vector.Hit, field string) bool {
	for _, row := range rows {
		if row.Properties[field] != nil {
			return false
		}
	}
	return true
}

func IsComplete(rows []vector.Hit, plan Plan, fingerprint *string, displayNumbers []int) bool {
	if len(rows) != plan.maxPage-plan.minPage+1 {
		return false
	}
	foundPages := make(map[int]bool, len(rows))
	for _, row := range rows {
		page, ok := row.Properties["page_number"].(int)
		if !ok || page < plan.minPage || page > plan.maxPage || foundPages[page] {
			return false
		}
		if storedFingerprint := courseindex.Optional[string](row.Properties, "content_fingerprint"); storedFingerprint != nil && fingerprint != nil && *storedFingerprint != *fingerprint {
			return false
		}
		if len(displayNumbers) > 0 {
			// Null numbers occur on pre-display-page segment rows and are
			// tolerated for legacy adoption. New writes always stamp them.
			if number, ok := row.Properties["display_page_number"].(int); ok && number != displayNumbers[page-1] {
				return false
			}
		}
		foundPages[page] = true
	}
	return true
}

func hasNoSummary(row vector.Hit) bool {
	text, _ := row.Properties["segment_summary"].(string)
	return text == ""
}
