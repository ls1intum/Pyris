package material

// This file identifies units and pages, and extracts these keys from rows.

import (
	"maps"
	"slices"

	"github.com/ls1intum/Pyris/internal/vector"
)

// SlidePosition is a slide that a user looks at. Page is the position in the
// file.
type SlidePosition struct {
	LectureUnitID int
	Page          int
}

// VideoPosition is a moment in a video that a user looks at. Timestamp is in
// seconds.
type VideoPosition struct {
	LectureUnitID int
	Timestamp     float64
}

// UnitKey identifies a lecture unit. Use all fields when rows are joined, even
// if the query has already filtered for some of them.
type UnitKey struct {
	BaseURL       string
	CourseID      int
	LectureID     int
	LectureUnitID int
}

// PageKey identifies a page of a unit. Whether Page is the position or the
// printed number depends on the use.
type PageKey struct {
	Unit UnitKey
	Page int
}

// UnitOf returns the unit that a row belongs to. The result is false if a part
// of the key is missing.
func UnitOf(hit vector.Hit) (UnitKey, bool) {
	properties := hit.Properties
	baseURL, hasBaseURL := properties["base_url"].(string)
	courseID, hasCourse := properties["course_id"].(int)
	lectureID, hasLecture := properties["lecture_id"].(int)
	unitID, hasUnit := properties["lecture_unit_id"].(int)
	return UnitKey{baseURL, courseID, lectureID, unitID}, hasBaseURL && hasCourse && hasLecture && hasUnit
}

// UnitsOf returns the units of all rows that belong to the installation at
// baseURL.
func UnitsOf(baseURL string, lists ...[]vector.Hit) map[UnitKey]bool {
	keys := make(map[UnitKey]bool)
	for _, list := range lists {
		for _, hit := range list {
			if key, ok := UnitOf(hit); ok && key.BaseURL == baseURL {
				keys[key] = true
			}
		}
	}
	return keys
}

// UnitIDs returns the sorted IDs of the units for a filter. An ID can appear in
// several keys, but only once in the result.
func UnitIDs(keys map[UnitKey]bool) []int {
	ids := make(map[int]struct{})
	for key := range keys {
		ids[key.LectureUnitID] = struct{}{}
	}
	return slices.Sorted(maps.Keys(ids))
}

// UnitsAndPages splits page keys into the units and the sorted page numbers. A
// filter with both finds more than the pages, so its result has to be compared
// with the keys.
func UnitsAndPages(positions map[PageKey]bool) (map[UnitKey]bool, []int) {
	units := make(map[UnitKey]bool)
	numbers := make(map[int]struct{})
	for position := range positions {
		units[position.Unit] = true
		numbers[position.Page] = struct{}{}
	}
	return units, slices.Sorted(maps.Keys(numbers))
}
