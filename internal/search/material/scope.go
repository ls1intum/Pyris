package material

import "strings"

type Scope struct {
	BaseURL                  string
	CourseID                 int
	LectureID, LectureUnitID *int
}

func (s Scope) Valid() bool {
	return s.CourseID != 0 && strings.TrimSpace(s.BaseURL) != ""
}

func (s Scope) Matches(properties map[string]any) bool {
	return properties["base_url"] == s.BaseURL &&
		properties["course_id"] == s.CourseID &&
		(s.LectureID == nil || properties["lecture_id"] == *s.LectureID) &&
		(s.LectureUnitID == nil || properties["lecture_unit_id"] == *s.LectureUnitID)
}
