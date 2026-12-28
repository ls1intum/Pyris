package material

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
		Segments:       MergePassages(previous.Segments, current.Segments),
		Transcriptions: MergePassages(previous.Transcriptions, current.Transcriptions),
		PageChunks:     MergePassages(previous.PageChunks, current.PageChunks),
	}
}

func MergePassages(first, second []Passage) []Passage {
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

func PassageFromHit(hit, unit vector.Hit, key UnitKey, collection string) Passage {
	meta, content := unit.Properties, hit.Properties
	p := Passage{
		UUID: hit.ID, BaseURL: key.BaseURL, CourseID: key.CourseID, LectureID: key.LectureID, LectureUnitID: key.LectureUnitID,
		CourseName: Text(meta, "course_name"), CourseDescription: Text(meta, "course_description"),
		CourseLanguage: Text(meta, "course_language"), LectureName: Text(meta, "lecture_name"),
		LectureUnitName: Text(meta, "lecture_unit_name"), LectureUnitLink: Text(meta, "lecture_unit_link"),
		VideoLink: Text(meta, "video_link"), PageNumber: Number(content, "page_number"), DisplayPageNumber: DisplayPage(content),
		Summary: Text(content, "segment_summary"),
	}
	switch collection {
	case vector.Lectures:
		p.Text = Text(content, "page_text_content")
		if language := Text(content, "course_language"); language != "" {
			p.CourseLanguage = language
		}
	case vector.LectureTranscriptions:
		p.Text = Text(content, "segment_text")
		p.Language = Text(content, "language")
		p.SegmentStartTime, _ = content["segment_start_time"].(float64)
		p.SegmentEndTime, _ = content["segment_end_time"].(float64)
	}
	return p
}
