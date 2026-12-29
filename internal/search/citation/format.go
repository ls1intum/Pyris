package citation

// This file writes passages as text for the model. The text is part of the
// prompt, so every character matters: the prompt cache of the providers and the
// stored prompt tests depend on it.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/search/material"
)

// Frame puts the text of a passage between markers, so that the model can tell
// it from instructions.
func Frame(text string) string { return "Content:\n---" + text + "---" }

// SourceIDLine returns the line that tells the model the ID of a source. It is
// empty for the ID 0, which means that the passage cannot be cited.
func SourceIDLine(id int) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("Source id: [src:%d]\n", id)
}

// formatPageReference returns the printed number for the user and the position
// in the file for tools. The prompt tells the model to name only the first one
// in an answer.
func formatPageReference(displayPage, physicalPage *int) string {
	page := "Page: unnumbered"
	if displayPage != nil && *displayPage > 0 {
		page = "Page: " + strconv.Itoa(*displayPage)
	}
	if physicalPage != nil {
		page += ", point-out id: " + strconv.Itoa(*physicalPage)
	}
	return page
}

// formatVideoTimestamp returns a time inside the segment as text. It rounds up,
// because rounding down would point to the end of the segment before. If the
// segment is too short for a whole second, the exact start is used.
func formatVideoTimestamp(start, end float64) string {
	whole := math.Ceil(start)
	if whole < end {
		return strconv.FormatFloat(whole, 'f', 0, 64)
	}
	return pythontext.Float(start)
}

// FormatLectureContent returns all passages of a search as one text. If
// registry is not nil, each slide and each part of a transcript gets a source
// ID. Summaries get none, because a user cannot open them.
func FormatLectureContent(content material.LectureContent, registry *Registry) string {
	var out strings.Builder
	out.WriteString("Lecture slide content:\n")
	for _, passage := range content.PageChunks {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s\n",
			passage.LectureName, passage.LectureID, passage.LectureUnitName, formatPageReference(passage.DisplayPageNumber, passage.PageNumber))
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterPageChunk(passage)))
		}
		out.WriteString(Frame(passage.Text))
		out.WriteString("\n\n")
	}
	out.WriteString("Lecture transcription content:\n")
	for _, passage := range content.Transcriptions {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s, Video timestamp: %ss\n",
			passage.LectureName, passage.LectureID, passage.LectureUnitName, formatPageReference(passage.PageNumber, nil),
			formatVideoTimestamp(passage.SegmentStartTime, passage.SegmentEndTime))
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterTranscription(passage)))
		}
		out.WriteString(Frame(passage.Text))
		out.WriteString("\n\n")
	}
	out.WriteString("Lecture segment content:\n")
	for _, passage := range content.Segments {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s\n%s\n\n",
			passage.LectureName, passage.LectureID, passage.LectureUnitName, formatPageReference(passage.DisplayPageNumber, nil),
			Frame(passage.Summary))
	}
	return out.String()
}

// formatFAQ returns one FAQ as text.
func formatFAQ(faq material.FAQ) string {
	return fmt.Sprintf("[FAQ ID: %d, FAQ Question: %s, FAQ Answer: %s]", faq.FAQID, faq.QuestionTitle, faq.QuestionAnswer)
}

// FormatFAQs returns all FAQs as one text, with source IDs if registry is not
// nil.
func FormatFAQs(faqs []material.FAQ, registry *Registry) string {
	var out strings.Builder
	for _, faq := range faqs {
		if registry != nil {
			out.WriteString(SourceIDLine(registry.registerFAQ(faq)))
		}
		out.WriteString(formatFAQ(faq))
		if registry != nil {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
