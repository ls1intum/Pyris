package material

// This file contains the content that the search returns.

import "github.com/ls1intum/Pyris/internal/vector"

// FAQ is a question with its answer from a course.
type FAQ struct {
	// UUID is the ID of the row in the vector database.
	UUID           string
	BaseURL        string
	QuestionTitle  string
	QuestionAnswer string
	CourseID       int
	// FAQID is the ID in Artemis.
	FAQID int
}

// Passage is a piece of a lecture unit together with the names that a user
// knows it by. It is the text of a slide, a part of a transcript, or a summary,
// depending on the collection it comes from.
type Passage struct {
	// UUID is the ID of the row in the vector database.
	UUID              string
	BaseURL           string
	CourseName        string
	CourseDescription string
	CourseLanguage    string
	LectureName       string
	LectureUnitName   string
	LectureUnitLink   string
	VideoLink         string
	// Text is empty for a summary.
	Text string
	// Summary is set for summaries, and for parts of a transcript that have
	// one.
	Summary string
	// Language is the language of a transcript. For slides, see CourseLanguage.
	Language      string
	CourseID      int
	LectureID     int
	LectureUnitID int
	// PageNumber is the position in the file, or the printed number for a
	// transcript.
	PageNumber *int
	// DisplayPageNumber is the printed number, or PageNumber if it is unknown.
	DisplayPageNumber *int
	// SegmentStartTime and SegmentEndTime are seconds from the start of the
	// video. They are only set for transcripts.
	SegmentStartTime float64
	SegmentEndTime   float64
}

// LectureContent is the result of a search, separated by where a passage comes
// from.
type LectureContent struct {
	// Segments are summaries of a slide and what was said about it.
	Segments []Passage
	// Transcriptions are parts of a transcript.
	Transcriptions []Passage
	// PageChunks are texts of slides.
	PageChunks []Passage
}

// MergeLectureContent combines the results of two searches without repeated
// passages.
func MergeLectureContent(previous, current LectureContent) LectureContent {
	return LectureContent{
		Segments:       MergePassages(previous.Segments, current.Segments),
		Transcriptions: MergePassages(previous.Transcriptions, current.Transcriptions),
		PageChunks:     MergePassages(previous.PageChunks, current.PageChunks),
	}
}

// MergePassages appends the passages of second that are not in first. The order
// is kept.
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

// PassageFromHit builds a passage from a row of collection and the row of its
// lecture unit. A page of slides can have its own language, which wins over
// that of the unit.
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
