package census

// This file counts lecture units.

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/vector"
)

// rowLimit is the largest number of rows that one query returns. If it is
// reached, the result is marked as truncated.
const rowLimit = 10000

// Reader counts rows. It has no state.
type Reader struct{ Index courseindex.Store }

// Lectures returns what is stored for every lecture unit of a course, sorted by
// ID. A unit is included if any collection has rows for it.
func (r *Reader) Lectures(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error) {
	result := api.IngestionCensusDTO{
		CourseId: courseID, CurrentPipelineVersion: api.Ptr(slides.PipelineVersion), Units: []api.IngestionCensusUnitDTO{},
	}
	ctx = vector.WithRetryBudget(ctx)
	if err := r.Index.DB.EnsureSchema(ctx); err != nil {
		return result, err
	}

	entries := make(map[int]api.IngestionCensusUnitDTO)
	entryOf := func(id int) api.IngestionCensusUnitDTO {
		entry := entries[id]
		entry.LectureUnitId = id
		return entry
	}
	courseFilter := func(collection string) vector.Filter {
		return vector.And(r.Index.DB.InstanceFilter(collection, baseURL), vector.Equal("course_id", courseID))
	}

	unitRows, limitReached, err := r.Index.Matching(ctx, vector.LectureUnits, baseURL, courseFilter(vector.LectureUnits), rowLimit, []string{
		"base_url", "lecture_id", "lecture_unit_id", "content_fingerprint", "expected_chunk_counts",
		"course_language", "ingestion_pipeline_version", "quality_score",
	})
	if err != nil {
		return result, err
	}
	result.Truncated = limitReached
	for _, row := range unitRows {
		id, ok := row.Properties["lecture_unit_id"].(int)
		if !ok {
			return result, fmt.Errorf("lecture index contains a unit without an ID")
		}
		entry := entryOf(id)
		entry.UnitRowCount++
		entry.LectureId = courseindex.Optional[int](row.Properties, "lecture_id")
		entry.ContentFingerprint = courseindex.Optional[string](row.Properties, "content_fingerprint")
		entry.CourseLanguage = courseindex.Optional[string](row.Properties, "course_language")
		entry.PipelineVersion = courseindex.Optional[int](row.Properties, "ingestion_pipeline_version")
		entry.QualityScore = courseindex.Optional[float64](row.Properties, "quality_score")
		entry.ExpectedChunkCount = nil
		if counts, ok := slides.ParseChunkCounts(row.Properties["expected_chunk_counts"]); ok {
			total := 0
			for _, count := range counts {
				total += count
			}
			entry.ExpectedChunkCount = &total
		}
		entries[id] = entry
	}

	for _, collection := range []string{vector.Lectures, vector.LectureTranscriptions, vector.LectureUnitSegments} {
		inCourse := courseFilter(collection)
		unitIDs, err := r.Index.DB.DistinctInts(ctx, collection, "lecture_unit_id", inCourse, rowLimit)
		if err != nil {
			return result, err
		}
		result.Truncated = result.Truncated || len(unitIDs) >= rowLimit
		properties := []string{"base_url", "lecture_id", "page_number"}
		if collection == vector.Lectures {
			properties = append(properties, "ingestion_run_id", "attachment_version", "display_page_number")
			// A damaged search index can hide a unit from this list. If it has
			// a record, its rows are counted anyway.
			for id, entry := range entries {
				if entry.UnitRowCount > 0 {
					unitIDs = append(unitIDs, id)
				}
			}
		}
		slices.Sort(unitIDs)
		for _, id := range slices.Compact(unitIDs) {
			filter := vector.And(inCourse, vector.Equal("lecture_unit_id", id))
			rows, limitReached, err := r.Index.Matching(ctx, collection, baseURL, filter, rowLimit, properties)
			if err != nil {
				return result, err
			}
			if len(rows) == 0 {
				// In an old collection, all rows up to the limit can belong to
				// other installations. The result is then uncertain, but the ID
				// is not returned, because it can be one of theirs.
				result.Truncated = result.Truncated || limitReached
				continue
			}
			entry := entryOf(id)
			entry.Truncated = entry.Truncated || limitReached
			for _, row := range rows {
				if entry.LectureId == nil {
					entry.LectureId = courseindex.Optional[int](row.Properties, "lecture_id")
				}
			}
			switch collection {
			case vector.Lectures:
				countPages(&entry, rows)
			case vector.LectureTranscriptions:
				entry.TranscriptionCount = len(rows)
			case vector.LectureUnitSegments:
				entry.SegmentCount = len(rows)
				entry.SegmentPageMin, entry.SegmentPageMax = propertyRange(rows, "page_number")
			}
			entries[id] = entry
		}
	}
	result.Units = make([]api.IngestionCensusUnitDTO, 0, len(entries))
	for _, entry := range entries {
		result.Units = append(result.Units, entry)
	}
	slices.SortFunc(result.Units, func(a, b api.IngestionCensusUnitDTO) int { return cmp.Compare(a.LectureUnitId, b.LectureUnitId) })
	return result, nil
}

// propertyRange returns the smallest and the largest value of a property. Both
// are nil if no row has it.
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

// countPages adds what is known about the slides of a unit to entry.
func countPages(entry *api.IngestionCensusUnitDTO, rows []vector.Hit) {
	entry.ChunkCount = len(rows)
	entry.ChunkPageMin, entry.ChunkPageMax = propertyRange(rows, "page_number")
	entry.ChunkVersionMin, entry.ChunkVersionMax = propertyRange(rows, "attachment_version")
	runIDs := make(map[any]bool)
	pages := make(map[int]bool)
	for _, row := range rows {
		runIDs[row.Properties["ingestion_run_id"]] = true
		if page, ok := row.Properties["page_number"].(int); ok && page > 0 {
			pages[page] = true
		}
		if row.Properties["display_page_number"] == nil {
			entry.NullDisplayCount++
		}
	}
	entry.GenerationCount = len(runIDs)
	entry.MissingPageCount = max(0, api.Value(entry.ChunkPageMax)-len(pages))
}
