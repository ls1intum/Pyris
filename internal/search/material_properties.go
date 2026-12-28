package search

import "slices"

var faqProperties = []string{"base_url", "course_id", "faq_id", "question_title", "question_answer"}

var (
	unitKeys       = []string{"base_url", "course_id", "lecture_id", "lecture_unit_id"}
	unitProperties = slices.Concat(unitKeys, []string{
		"course_name", "course_description", "course_language",
		"lecture_name", "lecture_unit_name", "lecture_unit_link", "video_link",
		"release_date", "slide_visibility",
	})
	globalUnitProperties = slices.Concat(unitKeys, []string{
		"course_name", "lecture_name", "lecture_unit_name", "release_date", "slide_visibility",
	})
	slideVisibilityProperties = slices.Concat(unitKeys, []string{"page_number", "display_page_number", "hidden_until"})
	slideProperties           = slices.Concat(slideVisibilityProperties, []string{"page_text_content", "course_language"})
	segmentProperties         = slices.Concat(slideVisibilityProperties, []string{"segment_summary"})
	transcriptionProperties   = slices.Concat(unitKeys, []string{
		"segment_text", "segment_summary", "segment_start_time", "segment_end_time", "language", "page_number",
	})
)

func getString(props map[string]any, field string) string {
	value, _ := props[field].(string)
	return value
}

func getInt(props map[string]any, field string) *int {
	if value, ok := props[field].(int); ok {
		return &value
	}
	return nil
}

func displayPage(props map[string]any) *int {
	if displayed := getInt(props, "display_page_number"); displayed != nil {
		return displayed
	}
	return getInt(props, "page_number")
}
