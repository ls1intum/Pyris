package ingest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	PipelineVersion = 1
	censusRowLimit  = 10000
)

func (s *Service) FAQCensus(ctx context.Context, baseURL string) (api.FaqCensusDTO, error) {
	out := api.FaqCensusDTO{Faqs: []api.FaqCensusEntryDTO{}}
	ctx = vector.WithRetry(ctx)
	if err := s.db.Ensure(ctx); err != nil {
		return out, err
	}
	exists, err := s.db.HasCollection(ctx, vector.FAQs)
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
		confirmed, err := s.db.Confirm(ctx, vector.FAQs, rows, s.cfg.LectureIngestion.CensusConfirmConcurrency)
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
				fingerprint := optionalProperty[string](row.Properties, "content_fingerprint")
				if entry.value.OwnedRowCount == 0 {
					entry.value.OwnedFingerprint = fingerprint
				} else if !equalOptional(entry.value.OwnedFingerprint, fingerprint) {
					entry.consensus = false
				}
				entry.value.OwnedRowCount++
			}
			entries[key] = entry
		}
		rows = rows[:0]
		return nil
	}

	err = s.db.Scan(ctx, vector.FAQs, []string{"base_url", "course_id", "faq_id", "content_fingerprint"}, func(row vector.Hit) error {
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

func equalOptional[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func optionalProperty[T any](properties map[string]any, field string) *T {
	value, ok := properties[field].(T)
	if !ok {
		return nil
	}
	return &value
}

func (s *Service) Census(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error) {
	out := api.IngestionCensusDTO{
		CourseId: courseID, CurrentPipelineVersion: api.Ptr(PipelineVersion), Units: []api.IngestionCensusUnitDTO{},
	}
	ctx = vector.WithRetry(ctx)
	if err := s.db.Ensure(ctx); err != nil {
		return out, err
	}

	entries := make(map[int]api.IngestionCensusUnitDTO)
	unit := func(id int) api.IngestionCensusUnitDTO {
		entry := entries[id]
		entry.LectureUnitId = id
		return entry
	}
	courseFilter := func(collection string) vector.Filter {
		return vector.And(s.db.InstanceFilter(collection, baseURL), vector.Equal("course_id", courseID))
	}

	units, capped, err := s.scopedRows(ctx, vector.LectureUnits, baseURL, courseFilter(vector.LectureUnits), censusRowLimit, []string{
		"base_url", "lecture_id", "lecture_unit_id", "content_fingerprint", "expected_chunk_counts",
		"course_language", "ingestion_pipeline_version", "quality_score",
	})
	if err != nil {
		return out, err
	}
	out.Truncated = capped
	for _, row := range units {
		id, ok := row.Properties["lecture_unit_id"].(int)
		if !ok {
			return out, fmt.Errorf("lecture index contains a unit without an ID")
		}
		entry := unit(id)
		entry.UnitRowCount++
		entry.LectureId = optionalProperty[int](row.Properties, "lecture_id")
		entry.ContentFingerprint = optionalProperty[string](row.Properties, "content_fingerprint")
		entry.CourseLanguage = optionalProperty[string](row.Properties, "course_language")
		entry.PipelineVersion = optionalProperty[int](row.Properties, "ingestion_pipeline_version")
		entry.QualityScore = optionalProperty[float64](row.Properties, "quality_score")
		entry.ExpectedChunkCount = nil
		if counts, ok := parseChunkCounts(row.Properties["expected_chunk_counts"]); ok {
			total := 0
			for _, count := range counts {
				total += count
			}
			entry.ExpectedChunkCount = &total
		}
		entries[id] = entry
	}

	for _, collection := range []string{vector.Lectures, vector.LectureTranscriptions, vector.LectureUnitSegments} {
		course := courseFilter(collection)
		groupIDs, err := s.db.GroupInts(ctx, collection, "lecture_unit_id", course, censusRowLimit)
		if err != nil {
			return out, err
		}
		out.Truncated = out.Truncated || len(groupIDs) >= censusRowLimit
		properties := []string{"base_url", "lecture_id", "page_number"}
		if collection == vector.Lectures {
			properties = append(properties, "ingestion_run_id", "attachment_version", "display_page_number")
			// A damaged secondary index can miss groups. The unit-row list
			// still identifies certified units that need exact counts.
			for id, entry := range entries {
				if entry.UnitRowCount > 0 {
					groupIDs = append(groupIDs, id)
				}
			}
		}
		slices.Sort(groupIDs)
		for _, id := range slices.Compact(groupIDs) {
			filter := vector.And(course, vector.Equal("lecture_unit_id", id))
			rows, truncated, err := s.scopedRows(ctx, collection, baseURL, filter, censusRowLimit, properties)
			if err != nil {
				return out, err
			}
			if len(rows) == 0 {
				// A capped legacy filter can match only other Artemis
				// instances. Report uncertainty without returning their IDs.
				out.Truncated = out.Truncated || truncated
				continue
			}
			entry := unit(id)
			entry.Truncated = entry.Truncated || truncated
			for _, row := range rows {
				if entry.LectureId == nil {
					entry.LectureId = optionalProperty[int](row.Properties, "lecture_id")
				}
			}
			switch collection {
			case vector.Lectures:
				pageCensus(&entry, rows)
			case vector.LectureTranscriptions:
				entry.TranscriptionCount = len(rows)
			case vector.LectureUnitSegments:
				entry.SegmentCount = len(rows)
				entry.SegmentPageMin, entry.SegmentPageMax = propertyRange(rows, "page_number")
			}
			entries[id] = entry
		}
	}
	out.Units = make([]api.IngestionCensusUnitDTO, 0, len(entries))
	for _, entry := range entries {
		out.Units = append(out.Units, entry)
	}
	slices.SortFunc(out.Units, func(a, b api.IngestionCensusUnitDTO) int { return cmp.Compare(a.LectureUnitId, b.LectureUnitId) })
	return out, nil
}

func parseChunkCounts(raw any) (map[int]int, bool) {
	serialized, ok := raw.(string)
	if !ok {
		return nil, false
	}
	var counts map[int]int
	if err := json.Unmarshal([]byte(serialized), &counts); err != nil || counts == nil {
		return nil, false
	}
	for page, count := range counts {
		if page < 1 || count < 1 {
			return nil, false
		}
	}
	return counts, true
}

func propertyRange(rows []vector.Hit, property string) (*int, *int) {
	var minimum, maximum *int
	for _, row := range rows {
		number, ok := row.Properties[property].(int)
		if !ok {
			continue
		}
		if minimum == nil || number < *minimum {
			minimum = api.Ptr(number)
		}
		if maximum == nil || number > *maximum {
			maximum = api.Ptr(number)
		}
	}
	return minimum, maximum
}

func pageCensus(entry *api.IngestionCensusUnitDTO, rows []vector.Hit) {
	entry.ChunkCount = len(rows)
	entry.ChunkPageMin, entry.ChunkPageMax = propertyRange(rows, "page_number")
	entry.ChunkVersionMin, entry.ChunkVersionMax = propertyRange(rows, "attachment_version")
	generations := make(map[any]bool)
	pages := make(map[int]bool)
	for _, row := range rows {
		generations[row.Properties["ingestion_run_id"]] = true
		if page, ok := row.Properties["page_number"].(int); ok && page > 0 {
			pages[page] = true
		}
		if row.Properties["display_page_number"] == nil {
			entry.NullDisplayCount++
		}
	}
	entry.GenerationCount = len(generations)
	entry.MissingPageCount = max(0, api.Value(entry.ChunkPageMax)-len(pages))
}
