package search

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var sourceLine = regexp.MustCompile(`Source id: \[src:(\d+)\]\n`)

type CitationSource struct {
	ID                                        int
	Type, EntityID, Page, Start, End, Content string
	deliveryText                              string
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
