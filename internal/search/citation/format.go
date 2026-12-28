package citation

import (
	"fmt"
	"math"
	"strconv"
	"strings"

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
	s := strconv.FormatFloat(start, 'g', -1, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}

func FormatLectureContent(content material.LectureContent, registry *Registry) string {
	var out strings.Builder
	out.WriteString("Lecture slide content:\n")
	for _, p := range content.PageChunks {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s\n",
			p.LectureName, p.LectureID, p.LectureUnitName, formatPageReference(p.DisplayPageNumber, p.PageNumber))
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterPageChunk(p)))
		}
		out.WriteString(Frame(p.Text))
		out.WriteString("\n\n")
	}
	out.WriteString("Lecture transcription content:\n")
	for _, p := range content.Transcriptions {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s, Video timestamp: %ss\n",
			p.LectureName, p.LectureID, p.LectureUnitName, formatPageReference(p.PageNumber, nil),
			formatVideoTimestamp(p.SegmentStartTime, p.SegmentEndTime))
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterTranscription(p)))
		}
		out.WriteString(Frame(p.Text))
		out.WriteString("\n\n")
	}
	out.WriteString("Lecture segment content:\n")
	for _, p := range content.Segments {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s\n%s\n\n",
			p.LectureName, p.LectureID, p.LectureUnitName, formatPageReference(p.DisplayPageNumber, nil),
			Frame(p.Summary))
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
