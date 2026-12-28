package summary

// This file decides whether the stored summaries can stay.

import (
	"slices"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/transcript"
	"github.com/ls1intum/Pyris/internal/vector"
)

// canReuseSummary reports whether the stored summaries belong to the content
// with this fingerprint. No summary can be missing or empty, because Artemis
// would not repeat a finished unit.
//
// Every fingerprint that is stored has to be the same, in the record of the unit
// and in the summaries. A summary may be without one.
//
// The record can be without a fingerprint for two reasons: it is older than the
// fingerprints, or a job has removed it before it changed the content and did
// not finish. The record is therefore accepted only if nothing in the unit comes
// from a newer job: no slide and no part of the transcript has the ID of a run,
// and no summary has a fingerprint.
func canReuseSummary(storedUnit vector.Hit, slidePlan slides.Plan, transcriptPlan transcript.Plan, plan Plan, fingerprint *string) bool {
	if storedUnit.ID == "" || fingerprint == nil || *fingerprint == "" ||
		!IsComplete(plan.Segments.Stored, plan, fingerprint, slidePlan.DisplayNumbers) || slices.ContainsFunc(plan.Segments.Stored, hasNoSummary) {
		return false
	}
	storedFingerprint := courseindex.Optional[string](storedUnit.Properties, "content_fingerprint")
	if storedFingerprint != nil {
		return *storedFingerprint == *fingerprint
	}

	return allWithout(slidePlan.Stored, "ingestion_run_id") &&
		allWithout(transcriptPlan.Stored, "ingestion_run_id") &&
		allWithout(plan.Segments.Stored, "content_fingerprint")
}

// allWithout reports whether no row has the property.
func allWithout(rows []vector.Hit, field string) bool {
	for _, row := range rows {
		if row.Properties[field] != nil {
			return false
		}
	}
	return true
}

// IsComplete reports whether rows contain one summary for every page of plan. A
// fingerprint and a printed number have to be right if they are stored. Old
// rows can be without them.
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
			if number, ok := row.Properties["display_page_number"].(int); ok && number != displayNumbers[page-1] {
				return false
			}
		}
		foundPages[page] = true
	}
	return true
}

// hasNoSummary reports whether the summary is empty. A model can use up its
// whole output with reasoning.
func hasNoSummary(row vector.Hit) bool {
	text, _ := row.Properties["segment_summary"].(string)
	return text == ""
}
