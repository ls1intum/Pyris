package search

import "github.com/ls1intum/Pyris/internal/vector"

type FAQ struct {
	UUID, BaseURL, QuestionTitle, QuestionAnswer string
	CourseID, FAQID                              int
}

type Passage struct {
	UUID, BaseURL, CourseName, CourseDescription, CourseLanguage string
	LectureName, LectureUnitName, LectureUnitLink, VideoLink     string
	Text, Summary, Language                                      string
	CourseID, LectureID, LectureUnitID                           int
	PageNumber, DisplayPageNumber                                *int
	SegmentStartTime, SegmentEndTime                             float64
}

type LectureContent struct {
	Segments, Transcriptions, PageChunks []Passage
}

func MergeLectureContent(previous, current LectureContent) LectureContent {
	return LectureContent{
		Segments:       mergePassages(previous.Segments, current.Segments),
		Transcriptions: mergePassages(previous.Transcriptions, current.Transcriptions),
		PageChunks:     mergePassages(previous.PageChunks, current.PageChunks),
	}
}

func mergePassages(first, second []Passage) []Passage {
	merged := make([]Passage, 0, len(first)+len(second))
	seen := make(map[string]bool, cap(merged))
	for _, list := range [][]Passage{first, second} {
		for _, passage := range list {
			if !seen[passage.UUID] {
				seen[passage.UUID] = true
				merged = append(merged, passage)
			}
		}
	}
	return merged
}

func passageFromHit(hit, unit vector.Hit, key unitKey, collection string) Passage {
	meta, content := unit.Properties, hit.Properties
	p := Passage{
		UUID: hit.ID, BaseURL: key.baseURL, CourseID: key.courseID, LectureID: key.lectureID, LectureUnitID: key.unitID,
		CourseName: getString(meta, "course_name"), CourseDescription: getString(meta, "course_description"),
		CourseLanguage: getString(meta, "course_language"), LectureName: getString(meta, "lecture_name"),
		LectureUnitName: getString(meta, "lecture_unit_name"), LectureUnitLink: getString(meta, "lecture_unit_link"),
		VideoLink: getString(meta, "video_link"), PageNumber: getInt(content, "page_number"), DisplayPageNumber: displayPage(content),
		Summary: getString(content, "segment_summary"),
	}
	switch collection {
	case vector.Lectures:
		p.Text = getString(content, "page_text_content")
		if language := getString(content, "course_language"); language != "" {
			p.CourseLanguage = language
		}
	case vector.LectureTranscriptions:
		p.Text = getString(content, "segment_text")
		p.Language = getString(content, "language")
		p.SegmentStartTime, _ = content["segment_start_time"].(float64)
		p.SegmentEndTime, _ = content["segment_end_time"].(float64)
	}
	return p
}
