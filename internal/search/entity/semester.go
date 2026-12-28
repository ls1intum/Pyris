package entity

// This file removes copies of an entity from other semesters.
//
// Courses are repeated each year, and their exercises are copied. Without a
// semester in the question, all copies fit equally well, and an old date could
// be given as the answer.

import (
	"regexp"
	"strings"
	"time"
)

// Patterns for semesters.
var (
	// semesterSuffix matches a semester at the end of a title, for example "(WS
	// 25/26)".
	semesterSuffix = regexp.MustCompile(`(?i)\s*\((?:ws\s?\d{2}/\d{2}|ss\s?\d{2})\)\s*$`)
	// datedQuery matches a question that names a semester or a year.
	datedQuery = regexp.MustCompile(`(?i)(?:\bws|\bss)\s?\d{2}|\b20\d{2}\b|semester`)
)

// stripSemester returns a title in lower case and without semesters, so that
// copies are equal.
func stripSemester(text string) string {
	text = strings.TrimSpace(text)
	for {
		shorter := semesterSuffix.ReplaceAllString(text, "")
		if shorter == text {
			return strings.ToLower(text)
		}
		text = shorter
	}
}

// DropSemesterTwins keeps one of several entities that have the same type and
// title in courses with the same name. The order does not change otherwise.
//
// Nothing is removed if the question names a semester. Nothing is removed from
// a group either if a course contains two entities with the same title, because
// it is then unclear which ones are copies.
func DropSemesterTwins(sources []Source, query string) []Source {
	if len(sources) == 0 || datedQuery.MatchString(query) {
		return sources
	}
	type twinKey struct{ kind, course, title string }
	type courseKey struct {
		id      int
		present bool
	}
	type twinGroup struct {
		byCourse map[courseKey][]Source
		courses  []courseKey
	}
	groups := make(map[twinKey]*twinGroup)
	var order []twinKey
	for _, source := range sources {
		course, title := "", stripSemester(source.Title)
		var owner courseKey
		if source.Course != nil {
			owner = courseKey{id: source.Course.Id, present: true}
			course = stripSemester(source.Course.Name)
		}
		key := twinKey{source.EntityType, course, title}
		group := groups[key]
		if group == nil {
			group = &twinGroup{byCourse: make(map[courseKey][]Source)}
			groups[key] = group
			order = append(order, key)
		}
		if len(group.byCourse[owner]) == 0 {
			group.courses = append(group.courses, owner)
		}
		group.byCourse[owner] = append(group.byCourse[owner], source)
	}
	now := time.Now()
	result := make([]Source, 0, len(sources))
	for _, key := range order {
		group := groups[key]
		unique := len(group.courses) > 1
		best := group.byCourse[group.courses[0]][0]
		for _, course := range group.courses {
			items := group.byCourse[course]
			if len(items) != 1 {
				unique = false
				break
			}
			if prefersSemester(items[0], best, now) {
				best = items[0]
			}
		}
		if unique {
			result = append(result, best)
		} else {
			for _, course := range group.courses {
				result = append(result, group.byCourse[course]...)
			}
		}
	}
	return result
}

// prefersSemester reports whether challenger is the better copy. The latest one
// that has already started wins. If none has started, the next one wins. An
// entity without a date loses.
func prefersSemester(challenger, incumbent Source, now time.Time) bool {
	challengerDate, incumbentDate := challenger.referenceDate, incumbent.referenceDate
	if challengerDate == nil || incumbentDate == nil {
		return challengerDate != nil
	}
	challengerStarted, incumbentStarted := !challengerDate.After(now), !incumbentDate.After(now)
	if challengerStarted != incumbentStarted {
		return challengerStarted
	}
	if challengerStarted {
		return challengerDate.After(*incumbentDate)
	}
	return challengerDate.Before(*incumbentDate)
}
