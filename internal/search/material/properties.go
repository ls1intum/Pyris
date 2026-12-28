package material

// This file lists the properties that searches read, and reads single values.

import "slices"

// Lists of properties for [vector.Query].
var (
	// UnitKeyProperties are the parts of a [UnitKey]. Every other list for
	// lecture content contains them.
	UnitKeyProperties = []string{"base_url", "course_id", "lecture_id", "lecture_unit_id"}
	// UnitProperties are needed to build a [Passage] and to check whether a
	// unit is visible.
	UnitProperties = slices.Concat(UnitKeyProperties, []string{
		"course_name", "course_description", "course_language",
		"lecture_name", "lecture_unit_name", "lecture_unit_link", "video_link",
		"release_date", "slide_visibility",
	})
	// UnitLabelProperties are the smaller list for the results of the global
	// search.
	UnitLabelProperties = slices.Concat(UnitKeyProperties, []string{
		"course_name", "lecture_name", "lecture_unit_name", "release_date", "slide_visibility",
	})
	// SlideVisibilityProperties are needed to check whether a slide is hidden.
	SlideVisibilityProperties = slices.Concat(UnitKeyProperties, []string{"page_number", "display_page_number", "hidden_until"})
	// SlideProperties are the properties of a slide with its text.
	SlideProperties = slices.Concat(SlideVisibilityProperties, []string{"page_text_content", "course_language"})
	// SegmentProperties are the properties of a summary.
	SegmentProperties = slices.Concat(SlideVisibilityProperties, []string{"segment_summary"})
	// TranscriptionProperties are the properties of a part of a transcript.
	TranscriptionProperties = slices.Concat(UnitKeyProperties, []string{
		"segment_text", "segment_summary", "segment_start_time", "segment_end_time", "language", "page_number",
	})
)

// Text returns a text property, or an empty string if it is missing.
func Text(properties map[string]any, field string) string {
	value, _ := properties[field].(string)
	return value
}

// Number returns an integer property, or nil if it is missing.
func Number(properties map[string]any, field string) *int {
	if value, ok := properties[field].(int); ok {
		return &value
	}
	return nil
}

// DisplayPage returns the printed page number, or the position in the file if
// there is none.
func DisplayPage(properties map[string]any) *int {
	if displayed := Number(properties, "display_page_number"); displayed != nil {
		return displayed
	}
	return Number(properties, "page_number")
}
