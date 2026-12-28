package material

import "slices"

var (
	UnitKeyProperties = []string{"base_url", "course_id", "lecture_id", "lecture_unit_id"}
	UnitProperties    = slices.Concat(UnitKeyProperties, []string{
		"course_name", "course_description", "course_language",
		"lecture_name", "lecture_unit_name", "lecture_unit_link", "video_link",
		"release_date", "slide_visibility",
	})
	UnitLabelProperties = slices.Concat(UnitKeyProperties, []string{
		"course_name", "lecture_name", "lecture_unit_name", "release_date", "slide_visibility",
	})
	SlideVisibilityProperties = slices.Concat(UnitKeyProperties, []string{"page_number", "display_page_number", "hidden_until"})
	SlideProperties           = slices.Concat(SlideVisibilityProperties, []string{"page_text_content", "course_language"})
	SegmentProperties         = slices.Concat(SlideVisibilityProperties, []string{"segment_summary"})
	TranscriptionProperties   = slices.Concat(UnitKeyProperties, []string{
		"segment_text", "segment_summary", "segment_start_time", "segment_end_time", "language", "page_number",
	})
)

func Text(properties map[string]any, field string) string {
	value, _ := properties[field].(string)
	return value
}

func Number(properties map[string]any, field string) *int {
	if value, ok := properties[field].(int); ok {
		return &value
	}
	return nil
}

func DisplayPage(properties map[string]any) *int {
	if displayed := Number(properties, "display_page_number"); displayed != nil {
		return displayed
	}
	return Number(properties, "page_number")
}
