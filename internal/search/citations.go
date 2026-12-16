package search

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	sourceMarker       = regexp.MustCompile(`\[src:(\d+)\]`)
	sourceLine         = regexp.MustCompile(`Source id: \[src:(\d+)\]\n`)
	brokenSourceMarker = regexp.MustCompile(`[ \t]*\[src:[^\]\n]{0,20}\]?`)
	citeBlock          = regexp.MustCompile(`[ \t]*\[cite:[^\]]*\]?`)
	markerChain        = regexp.MustCompile(`[ \t]*\[src:\d+\](?:[ \t]*\[src:\d+\])*`)
	markdownCode       = regexp.MustCompile("(?s:```.*?(?:```|\\z))|`[^`\n]+`")
	pendingMarker      = regexp.MustCompile(`\[(?:s(?:r(?:c(?::\d*)?)?)?)?\z|\[c(?:i(?:t(?:e(?::[^\]\n]*)?)?)?)?\z`)
)

type CitationSource struct {
	ID                                        int
	Type, EntityID, Page, Start, End, Content string
	deliveryText                              string
}

type CitationLabel struct {
	Keyword string
	Summary string
}

func (s CitationSource) citeBlock(label CitationLabel) string {
	return fmt.Sprintf("[cite:%s:%s:%s:%s:%s:%s:%s]",
		s.Type, s.EntityID, s.Page, s.Start, s.End, label.Keyword, label.Summary)
}

// CitationRegistry assigns source identifiers for one agent turn.
type CitationRegistry struct {
	mu              sync.Mutex
	byKey           map[sourceKey]int
	sources         []CitationSource
	requireDelivery bool
	delivered       map[int]bool
}

type sourceKey struct {
	kind string
	id   string
}

func NewCitationRegistry(requireDelivery bool) *CitationRegistry {
	return &CitationRegistry{
		byKey:           make(map[sourceKey]int),
		requireDelivery: requireDelivery,
		delivered:       make(map[int]bool),
	}
}

func (r *CitationRegistry) register(kind, key string, source CitationSource) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	identifier := sourceKey{kind, key}
	if id := r.byKey[identifier]; id != 0 {
		return id
	}
	source.ID = len(r.sources) + 1
	r.byKey[identifier] = source.ID
	r.sources = append(r.sources, source)
	return source.ID
}

func (r *CitationRegistry) RegisterPageChunk(p Passage) int {
	if p.Text == "" || p.PageNumber == nil {
		return 0
	}
	return r.register("slide", p.UUID, CitationSource{
		Type: "L", EntityID: strconv.Itoa(p.LectureUnitID), Page: strconv.Itoa(*p.PageNumber),
		Content: p.Text, deliveryText: FramedContent(p.Text),
	})
}

func (r *CitationRegistry) RegisterTranscription(p Passage) int {
	if p.Text == "" {
		return 0
	}
	return r.register("transcription", p.UUID, CitationSource{
		Type: "L", EntityID: strconv.Itoa(p.LectureUnitID),
		Start: strconv.Itoa(int(p.SegmentStartTime)), End: strconv.Itoa(int(p.SegmentEndTime)),
		Content: p.Text, deliveryText: FramedContent(p.Text),
	})
}

func (r *CitationRegistry) RegisterFAQ(faq FAQ) int {
	content := strings.TrimSpace(faq.QuestionTitle + " " + faq.QuestionAnswer)
	if faq.FAQID == 0 || content == "" {
		return 0
	}
	entityID := strconv.Itoa(faq.FAQID)
	return r.register("faq", entityID, CitationSource{
		Type: "F", EntityID: entityID, Content: content, deliveryText: formatFAQ(faq),
	})
}

func (r *CitationRegistry) Get(id int) (CitationSource, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id <= 0 || id > len(r.sources) {
		return CitationSource{}, false
	}
	return r.sources[id-1], true
}

func (r *CitationRegistry) Citable(id int) (CitationSource, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id <= 0 || id > len(r.sources) || r.requireDelivery && !r.delivered[id] {
		return CitationSource{}, false
	}
	return r.sources[id-1], true
}

// MarkDelivered permits citations only to complete passages delivered to the model.
func (r *CitationRegistry) MarkDelivered(message string) {
	if !r.requireDelivery || !strings.Contains(message, "Source id: [src:") {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	consumed := 0
	for _, match := range sourceLine.FindAllStringSubmatchIndex(message, -1) {
		id, _ := strconv.Atoi(message[match[2]:match[3]])
		if match[0] < consumed || id <= 0 || id > len(r.sources) {
			continue
		}
		source := r.sources[id-1]
		if strings.HasPrefix(message[match[1]:], source.deliveryText) {
			r.delivered[id] = true
			consumed = match[1] + len(source.deliveryText)
		} else if strings.HasPrefix(source.deliveryText, message[match[1]:]) {
			break
		}
	}
}

func FramedContent(text string) string { return "Content:\n---" + text + "---" }

func SourceIDLine(id int) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("Source id: [src:%d]\n", id)
}

func mapProse(text string, transform func(string) string) string {
	var out strings.Builder
	last := 0
	for _, pos := range markdownCode.FindAllStringIndex(text, -1) {
		out.WriteString(transform(text[last:pos[0]]))
		out.WriteString(text[pos[0]:pos[1]])
		last = pos[1]
	}
	out.WriteString(transform(text[last:]))
	return out.String()
}

func StripCiteBlocks(text string) string { return citeBlock.ReplaceAllString(text, "") }

func StripSourceMarkers(text string) string {
	return mapProse(StripCiteBlocks(text), func(prose string) string {
		return brokenSourceMarker.ReplaceAllString(markerChain.ReplaceAllString(prose, ""), "")
	})
}

func CitedSourceIDs(text string, registry *CitationRegistry) []int {
	var ids []int
	seen := make(map[int]bool)
	mapProse(text, func(prose string) string {
		for _, match := range sourceMarker.FindAllStringSubmatch(prose, -1) {
			id, _ := strconv.Atoi(match[1])
			if seen[id] {
				continue
			}
			if _, ok := registry.Citable(id); ok {
				ids = append(ids, id)
				seen[id] = true
			}
		}
		return ""
	})
	return ids
}

func RenderCitations(text string, registry *CitationRegistry, labels map[int]CitationLabel) string {
	return mapProse(StripCiteBlocks(text), func(prose string) string {
		converted := markerChain.ReplaceAllStringFunc(prose, func(chain string) string {
			var blocks strings.Builder
			seen := make(map[int]bool)
			for _, match := range sourceMarker.FindAllStringSubmatch(chain, -1) {
				id, _ := strconv.Atoi(match[1])
				if seen[id] {
					continue
				}
				source, ok := registry.Citable(id)
				if ok {
					blocks.WriteByte(' ')
					blocks.WriteString(source.citeBlock(labels[id]))
					seen[id] = true
				}
			}
			return blocks.String()
		})
		return brokenSourceMarker.ReplaceAllString(converted, "")
	})
}

func CitationFreeDraft(text string) string {
	draft := StripSourceMarkers(text)
	spans := markdownCode.FindAllStringIndex(draft, -1)
	if len(spans) > 0 && spans[len(spans)-1][1] == len(draft) {
		return draft
	}
	return pendingMarker.ReplaceAllString(draft, "")
}

func FormatPageReference(displayPage, physicalPage *int) string {
	page := "Page: unnumbered"
	if displayPage != nil && *displayPage > 0 {
		page = "Page: " + strconv.Itoa(*displayPage)
	}
	if physicalPage != nil {
		page += ", point-out id: " + strconv.Itoa(*physicalPage)
	}
	return page
}

func FormatVideoTimestamp(start, end float64) string {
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

func FormatLectureContent(content LectureContent, registry *CitationRegistry) string {
	var out strings.Builder
	out.WriteString("Lecture slide content:\n")
	for _, p := range content.PageChunks {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s\n",
			p.LectureName, p.LectureID, p.LectureUnitName, FormatPageReference(p.DisplayPageNumber, p.PageNumber))
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterPageChunk(p)))
		}
		out.WriteString(FramedContent(p.Text))
		out.WriteString("\n\n")
	}
	out.WriteString("Lecture transcription content:\n")
	for _, p := range content.Transcriptions {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s, Video timestamp: %ss\n",
			p.LectureName, p.LectureID, p.LectureUnitName, FormatPageReference(p.PageNumber, nil),
			FormatVideoTimestamp(p.SegmentStartTime, p.SegmentEndTime))
		if registry != nil {
			out.WriteString(SourceIDLine(registry.RegisterTranscription(p)))
		}
		out.WriteString(FramedContent(p.Text))
		out.WriteString("\n\n")
	}
	out.WriteString("Lecture segment content:\n")
	for _, p := range content.Segments {
		fmt.Fprintf(&out, "Lecture: %s (lecture ID %d), Unit: %s, %s\n%s\n\n",
			p.LectureName, p.LectureID, p.LectureUnitName, FormatPageReference(p.DisplayPageNumber, nil),
			FramedContent(p.Summary))
	}
	return out.String()
}

func formatFAQ(faq FAQ) string {
	return fmt.Sprintf("[FAQ ID: %d, FAQ Question: %s, FAQ Answer: %s]", faq.FAQID, faq.QuestionTitle, faq.QuestionAnswer)
}

func FormatFAQs(faqs []FAQ, registry *CitationRegistry) string {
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
