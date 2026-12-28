package search

import (
	"context"
	"slices"

	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

const retrievalCeiling = 10_000

func (s *Service) keysFilter(collection, baseURL string, keys map[material.UnitKey]bool) vector.Filter {
	return vector.And(s.db.InstanceFilter(collection, baseURL),
		vector.ContainsAny("lecture_unit_id", material.UnitIDs(keys)))
}

func (s *Service) unitMetadata(ctx context.Context, baseURL string, keys map[material.UnitKey]bool, properties []string) (map[material.UnitKey]vector.Hit, error) {
	metadata := make(map[material.UnitKey]vector.Hit, len(keys))
	// Legacy word-tokenized instance fields may match extra rows. Read beyond
	// the expected one row per key without exceeding Weaviate's row ceiling.
	for batch := range slices.Chunk(material.UnitIDs(keys), retrievalCeiling/10) {
		rows, err := s.db.Search(ctx, vector.LectureUnits, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureUnits, baseURL), vector.ContainsAny("lecture_unit_id", batch)),
			Properties: properties, Limit: max(100, len(batch)*10),
		})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if key, ok := material.UnitOf(row); ok && keys[key] {
				metadata[key] = row
			}
		}
	}
	return metadata, nil
}

func (s *Service) slidesByDisplayPage(ctx context.Context, baseURL string, positions map[material.PageKey]bool) (map[material.PageKey][]vector.Hit, error) {
	result := make(map[material.PageKey][]vector.Hit)
	if len(positions) == 0 {
		return result, nil
	}
	units, numbers := material.UnitsAndPages(positions)
	rows, err := s.db.Search(ctx, vector.Lectures, vector.Query{
		Filter: vector.And(s.keysFilter(vector.Lectures, baseURL, units), vector.Or(
			vector.ContainsAny("display_page_number", numbers), vector.ContainsAny("page_number", numbers),
		)),
		Properties: material.SlideVisibilityProperties, Limit: retrievalCeiling,
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		unit, ok := material.UnitOf(row)
		page := material.DisplayPage(row.Properties)
		if ok && page != nil && material.Number(row.Properties, "page_number") != nil {
			if key := (material.PageKey{Unit: unit, Page: *page}); positions[key] {
				result[key] = append(result[key], row)
			}
		}
	}
	return result, nil
}

func (s *Service) scopeFilter(collection string, scope material.Scope) vector.Filter {
	filters := []vector.Filter{
		s.db.InstanceFilter(collection, scope.BaseURL),
		vector.Equal("course_id", scope.CourseID),
	}
	if scope.LectureID != nil {
		filters = append(filters, vector.Equal("lecture_id", *scope.LectureID))
	}
	if scope.LectureUnitID != nil {
		filters = append(filters, vector.Equal("lecture_unit_id", *scope.LectureUnitID))
	}
	return vector.And(filters...)
}
