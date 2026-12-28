package material

import "github.com/ls1intum/Pyris/internal/vector"

type FAQ struct {
	UUID           string
	BaseURL        string
	QuestionTitle  string
	QuestionAnswer string
	CourseID       int
	FAQID          int
}

type Passage struct {
	UUID              string
	BaseURL           string
	CourseName        string
	CourseDescription string
	CourseLanguage    string
	LectureName       string
	LectureUnitName   string
	LectureUnitLink   string
	VideoLink         string
	Text              string
	Summary           string
	Language          string
	CourseID          int
	LectureID         int
	LectureUnitID     int
	PageNumber        *int
	DisplayPageNumber *int
	SegmentStartTime  float64
	SegmentEndTime    float64
}

type LectureContent struct {
	Segments       []Passage
	Transcriptions []Passage
	PageChunks     []Passage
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
	metadata, content := unit.Properties, hit.Properties
	passage := Passage{
		UUID: hit.ID, BaseURL: key.BaseURL, CourseID: key.CourseID, LectureID: key.LectureID, LectureUnitID: key.LectureUnitID,
		CourseName: Text(metadata, "course_name"), CourseDescription: Text(metadata, "course_description"),
		CourseLanguage: Text(metadata, "course_language"), LectureName: Text(metadata, "lecture_name"),
		LectureUnitName: Text(metadata, "lecture_unit_name"), LectureUnitLink: Text(metadata, "lecture_unit_link"),
		VideoLink: Text(metadata, "video_link"), PageNumber: Number(content, "page_number"), DisplayPageNumber: DisplayPage(content),
		Summary: Text(content, "segment_summary"),
	}
	switch collection {
	case vector.Lectures:
		passage.Text = Text(content, "page_text_content")
		if language := Text(content, "course_language"); language != "" {
			passage.CourseLanguage = language
		}
	case vector.LectureTranscriptions:
		passage.Text = Text(content, "segment_text")
		passage.Language = Text(content, "language")
		passage.SegmentStartTime, _ = content["segment_start_time"].(float64)
		passage.SegmentEndTime, _ = content["segment_end_time"].(float64)
	}
	return passage
}
