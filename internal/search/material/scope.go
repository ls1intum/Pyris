package material

// This file limits a search to a course.

import "strings"

// Scope says where a chat may search: in a course of an installation, or only
// in one lecture or lecture unit of it.
type Scope struct {
	BaseURL  string
	CourseID int
	// LectureID and LectureUnitID are nil if the search is not limited to them.
	LectureID     *int
	LectureUnitID *int
}

// Valid reports whether the scope names a course and an installation. A search
// without them would cross the border between installations, so it finds
// nothing.
func (s Scope) Valid() bool {
	return s.CourseID != 0 && strings.TrimSpace(s.BaseURL) != ""
}

// Matches reports whether a row is inside the scope. The filter of a query is
// not enough, see [vector.Client.InstanceFilter].
func (s Scope) Matches(properties map[string]any) bool {
	return properties["base_url"] == s.BaseURL &&
		properties["course_id"] == s.CourseID &&
		(s.LectureID == nil || properties["lecture_id"] == *s.LectureID) &&
		(s.LectureUnitID == nil || properties["lecture_unit_id"] == *s.LectureUnitID)
}
