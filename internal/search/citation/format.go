package citation

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/search/material"
)

func Frame(text string) string { return "Content:\n---" + text + "---" }

func SourceIDLine(id int) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("Source id: [src:%d]\n", id)
}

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

func formatVideoTimestamp(start, end float64) string {
	whole := math.Ceil(start)
	if whole < end {
		return strconv.FormatFloat(whole, 'f', 0, 64)
	}
	return pythontext.Float(start)
}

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

func formatFAQ(faq material.FAQ) string {
	return fmt.Sprintf("[FAQ ID: %d, FAQ Question: %s, FAQ Answer: %s]", faq.FAQID, faq.QuestionTitle, faq.QuestionAnswer)
}

func FormatFAQs(faqs []material.FAQ, registry *Registry) string {
	var out strings.Builder
	for _, faq := range faqs {
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterFAQ(faq)))
		}
		out.WriteString(formatFAQ(faq))
		if registry != nil {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
