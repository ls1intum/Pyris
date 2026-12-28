package material

import (
	"maps"
	"slices"

	"github.com/ls1intum/Pyris/internal/vector"
)

type SlidePosition struct {
	LectureUnitID int
	Page          int
}

type VideoPosition struct {
	LectureUnitID int
	Timestamp     float64
}

// Include every part of the Artemis identity in the join, even when a query
// already has an instance and unit ID filter.
type UnitKey struct {
	BaseURL       string
	CourseID      int
	LectureID     int
	LectureUnitID int
}

type PageKey struct {
	Unit UnitKey
	Page int
}

func UnitOf(hit vector.Hit) (UnitKey, bool) {
	properties := hit.Properties
	baseURL, hasBaseURL := properties["base_url"].(string)
	courseID, hasCourse := properties["course_id"].(int)
	lectureID, hasLecture := properties["lecture_id"].(int)
	unitID, hasUnit := properties["lecture_unit_id"].(int)
	return UnitKey{baseURL, courseID, lectureID, unitID}, hasBaseURL && hasCourse && hasLecture && hasUnit
}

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

func UnitIDs(keys map[UnitKey]bool) []int {
	ids := make(map[int]struct{})
	for key := range keys {
		ids[key.LectureUnitID] = struct{}{}
	}
	return slices.Sorted(maps.Keys(ids))
}

func UnitsAndPages(positions map[PageKey]bool) (map[UnitKey]bool, []int) {
	units := make(map[UnitKey]bool)
	numbers := make(map[int]struct{})
	for position := range positions {
		units[position.Unit] = true
		numbers[position.Page] = struct{}{}
	}
	return units, slices.Sorted(maps.Keys(numbers))
}
