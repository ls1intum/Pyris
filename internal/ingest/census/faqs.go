package census

// This file counts FAQs.

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

// FAQs returns the number of rows for every FAQ of an installation, sorted by
// course and ID.
//
// Rows without an address were written before it was stored. Nobody knows their
// installation, so they are counted separately for everybody who asks. If the
// rows of an FAQ have different fingerprints, none is returned, and Artemis
// sends the FAQ again.
func (r *Reader) FAQs(ctx context.Context, baseURL string) (api.FaqCensusDTO, error) {
	result := api.FaqCensusDTO{Faqs: []api.FaqCensusEntryDTO{}}
	ctx = vector.WithRetryBudget(ctx)
	if err := r.Index.DB.EnsureSchema(ctx); err != nil {
		return result, err
	}
	exists, err := r.Index.DB.HasCollection(ctx, vector.FAQs)
	if err != nil || !exists {
		return result, err
	}

	type faqKey struct{ courseID, faqID int }
	type faqEntry struct {
		value           api.FaqCensusEntryDTO
		sameFingerprint bool
	}
	entries := make(map[faqKey]faqEntry)
	rows := make([]vector.Hit, 0, 100)
	// countRows checks and counts the collected rows. They are handled in
	// groups, so that a large collection does not have to fit into memory.
	countRows := func() error {
		confirmed, err := r.Index.DB.ConfirmStored(ctx, vector.FAQs, rows, r.Index.Config.LectureIngestion.CensusConfirmConcurrency)
		if err != nil {
			return err
		}
		for _, row := range confirmed {
			courseID, hasCourse := row.Properties["course_id"].(int)
			faqID, hasFAQ := row.Properties["faq_id"].(int)
			if !hasCourse || !hasFAQ {
				return fmt.Errorf("FAQ index contains an invalid identity")
			}
			key := faqKey{courseID, faqID}
			entry, found := entries[key]
			if !found {
				entry = faqEntry{value: api.FaqCensusEntryDTO{CourseId: courseID, FaqId: faqID}, sameFingerprint: true}
			}
			if row.Properties["base_url"] != baseURL {
				entry.value.LegacyRowCount++
			} else {
				fingerprint := courseindex.Optional[string](row.Properties, "content_fingerprint")
				if entry.value.OwnedRowCount == 0 {
					entry.value.OwnedFingerprint = fingerprint
				} else if !courseindex.EqualOptional(entry.value.OwnedFingerprint, fingerprint) {
					entry.sameFingerprint = false
				}
				entry.value.OwnedRowCount++
			}
			entries[key] = entry
		}
		rows = rows[:0]
		return nil
	}

	err = r.Index.DB.Scan(ctx, vector.FAQs, []string{"base_url", "course_id", "faq_id", "content_fingerprint"}, func(row vector.Hit) error {
		rowURL, _ := row.Properties["base_url"].(string)
		if rowURL != "" && rowURL != baseURL {
			return nil
		}
		rows = append(rows, row)
		if len(rows) == cap(rows) {
			return countRows()
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if err := countRows(); err != nil {
		return result, err
	}
	result.Faqs = make([]api.FaqCensusEntryDTO, 0, len(entries))
	for _, entry := range entries {
		if !entry.sameFingerprint {
			entry.value.OwnedFingerprint = nil
		}
		result.Faqs = append(result.Faqs, entry.value)
	}
	slices.SortFunc(result.Faqs, func(a, b api.FaqCensusEntryDTO) int {
		if byCourse := cmp.Compare(a.CourseId, b.CourseId); byCourse != 0 {
			return byCourse
		}
		return cmp.Compare(a.FaqId, b.FaqId)
	})
	return result, nil
}
