package search

import (
	"maps"
	"slices"

	"github.com/ls1intum/Pyris/internal/vector"
)

type ContextPage struct {
	LectureUnitID int
	Page          int
}

type ContextTimestamp struct {
	LectureUnitID int
	Timestamp     float64
}

// Include every part of the Artemis identity in the join, even when a query
// already has an instance and unit ID filter.
type unitKey struct {
	baseURL                     string
	courseID, lectureID, unitID int
}

type pageKey struct {
	unit unitKey
	page int
}

func unitFor(hit vector.Hit) (unitKey, bool) {
	props := hit.Properties
	owner, hasOwner := props["base_url"].(string)
	course, hasCourse := props["course_id"].(int)
	lecture, hasLecture := props["lecture_id"].(int)
	unit, hasUnit := props["lecture_unit_id"].(int)
	return unitKey{owner, course, lecture, unit}, hasOwner && hasCourse && hasLecture && hasUnit
}

func collectUnitKeys(baseURL string, lists ...[]vector.Hit) map[unitKey]bool {
	keys := make(map[unitKey]bool)
	for _, list := range lists {
		for _, hit := range list {
			if key, ok := unitFor(hit); ok && key.baseURL == baseURL {
				keys[key] = true
			}
		}
	}
	return keys
}

func unitIDs(keys map[unitKey]bool) []int {
	ids := make(map[int]struct{})
	for key := range keys {
		ids[key.unitID] = struct{}{}
	}
	return slices.Sorted(maps.Keys(ids))
}

func splitPages(positions map[pageKey]bool) (map[unitKey]bool, []int) {
	units := make(map[unitKey]bool)
	numbers := make(map[int]struct{})
	for position := range positions {
		units[position.unit] = true
		numbers[position.page] = struct{}{}
	}
	return units, slices.Sorted(maps.Keys(numbers))
}
