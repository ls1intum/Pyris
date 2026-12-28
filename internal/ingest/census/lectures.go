package census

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

const censusRowLimit = 10000

type Reader struct{ Index courseindex.Store }

func (s *Reader) Lectures(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error) {
	out := api.IngestionCensusDTO{
		CourseId: courseID, CurrentPipelineVersion: api.Ptr(slides.PipelineVersion), Units: []api.IngestionCensusUnitDTO{},
	}
	ctx = vector.WithRetry(ctx)
	if err := s.Index.DB.Ensure(ctx); err != nil {
		return out, err
	}

	entries := make(map[int]api.IngestionCensusUnitDTO)
	unit := func(id int) api.IngestionCensusUnitDTO {
		entry := entries[id]
		entry.LectureUnitId = id
		return entry
	}
	courseFilter := func(collection string) vector.Filter {
		return vector.And(s.Index.DB.InstanceFilter(collection, baseURL), vector.Equal("course_id", courseID))
	}

	units, capped, err := s.Index.Matching(ctx, vector.LectureUnits, baseURL, courseFilter(vector.LectureUnits), censusRowLimit, []string{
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
		course := courseFilter(collection)
		groupIDs, err := s.Index.DB.GroupInts(ctx, collection, "lecture_unit_id", course, censusRowLimit)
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
			rows, truncated, err := s.Index.Matching(ctx, collection, baseURL, filter, censusRowLimit, properties)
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
					entry.LectureId = courseindex.Optional[int](row.Properties, "lecture_id")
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
