package census

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Reader) FAQs(ctx context.Context, baseURL string) (api.FaqCensusDTO, error) {
	out := api.FaqCensusDTO{Faqs: []api.FaqCensusEntryDTO{}}
	ctx = vector.WithRetry(ctx)
	if err := s.Index.DB.Ensure(ctx); err != nil {
		return out, err
	}
	exists, err := s.Index.DB.HasCollection(ctx, vector.FAQs)
	if err != nil || !exists {
		return out, err
	}

	type faqKey struct{ courseID, faqID int }
	type faqEntry struct {
		value     api.FaqCensusEntryDTO
		consensus bool
	}
	entries := make(map[faqKey]faqEntry)
	rows := make([]vector.Hit, 0, 100)
	confirm := func() error {
		confirmed, err := s.Index.DB.Confirm(ctx, vector.FAQs, rows, s.Index.Config.LectureIngestion.CensusConfirmConcurrency)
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
				entry = faqEntry{value: api.FaqCensusEntryDTO{CourseId: courseID, FaqId: faqID}, consensus: true}
			}
			if row.Properties["base_url"] != baseURL {
				entry.value.LegacyRowCount++
			} else {
				fingerprint := courseindex.Optional[string](row.Properties, "content_fingerprint")
				if entry.value.OwnedRowCount == 0 {
					entry.value.OwnedFingerprint = fingerprint
				} else if !courseindex.EqualOptional(entry.value.OwnedFingerprint, fingerprint) {
					entry.consensus = false
				}
				entry.value.OwnedRowCount++
			}
			entries[key] = entry
		}
		rows = rows[:0]
		return nil
	}

	err = s.Index.DB.Scan(ctx, vector.FAQs, []string{"base_url", "course_id", "faq_id", "content_fingerprint"}, func(row vector.Hit) error {
		rowURL, _ := row.Properties["base_url"].(string)
		if rowURL != "" && rowURL != baseURL {
			return nil
		}
		rows = append(rows, row)
		if len(rows) == cap(rows) {
			return confirm()
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if err := confirm(); err != nil {
		return out, err
	}
	out.Faqs = make([]api.FaqCensusEntryDTO, 0, len(entries))
	for _, entry := range entries {
		if !entry.consensus {
			entry.value.OwnedFingerprint = nil
		}
		out.Faqs = append(out.Faqs, entry.value)
	}
	slices.SortFunc(out.Faqs, func(a, b api.FaqCensusEntryDTO) int {
		if byCourse := cmp.Compare(a.CourseId, b.CourseId); byCourse != 0 {
			return byCourse
		}
		return cmp.Compare(a.FaqId, b.FaqId)
	})
	return out, nil
}
