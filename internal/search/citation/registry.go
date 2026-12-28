package citation

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/ls1intum/Pyris/internal/search/material"
)

var sourceLine = regexp.MustCompile(`Source id: \[src:(\d+)\]\n`)

type Source struct {
	ID                                        int
	Type, EntityID, Page, Start, End, Content string
	deliveryText                              string
}

func (s Source) citeBlock(label Label) string {
	return fmt.Sprintf("[cite:%s:%s:%s:%s:%s:%s:%s]",
		s.Type, s.EntityID, s.Page, s.Start, s.End, label.Keyword, label.Summary)
}

// CitationRegistry assigns source identifiers for one agent turn.
type Registry struct {
	mu              sync.Mutex
	byKey           map[sourceKey]int
	sources         []Source
	requireDelivery bool
	delivered       map[int]bool
}

type sourceKey struct {
	kind string
	id   string
}

func NewRegistry(requireDelivery bool) *Registry {
	return &Registry{
		byKey:           make(map[sourceKey]int),
		requireDelivery: requireDelivery,
		delivered:       make(map[int]bool),
	}
}

func (r *Registry) register(kind, key string, source Source) int {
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

func (r *Registry) RegisterPageChunk(p material.Passage) int {
	if p.Text == "" || p.PageNumber == nil {
		return 0
	}
	return r.register("slide", p.UUID, Source{
		Type: "L", EntityID: strconv.Itoa(p.LectureUnitID), Page: strconv.Itoa(*p.PageNumber),
		Content: p.Text, deliveryText: Frame(p.Text),
	})
}

func (r *Registry) RegisterTranscription(p material.Passage) int {
	if p.Text == "" {
		return 0
	}
	return r.register("transcription", p.UUID, Source{
		Type: "L", EntityID: strconv.Itoa(p.LectureUnitID),
		Start: strconv.Itoa(int(p.SegmentStartTime)), End: strconv.Itoa(int(p.SegmentEndTime)),
		Content: p.Text, deliveryText: Frame(p.Text),
	})
}

func (r *Registry) RegisterFAQ(faq material.FAQ) int {
	content := strings.TrimSpace(faq.QuestionTitle + " " + faq.QuestionAnswer)
	if faq.FAQID == 0 || content == "" {
		return 0
	}
	entityID := strconv.Itoa(faq.FAQID)
	return r.register("faq", entityID, Source{
		Type: "F", EntityID: entityID, Content: content, deliveryText: formatFAQ(faq),
	})
}

func (r *Registry) Get(id int) (Source, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id <= 0 || id > len(r.sources) {
		return Source{}, false
	}
	return r.sources[id-1], true
}

func (r *Registry) Citable(id int) (Source, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id <= 0 || id > len(r.sources) || r.requireDelivery && !r.delivered[id] {
		return Source{}, false
	}
	return r.sources[id-1], true
}

// MarkDelivered permits citations only to complete passages delivered to the model.
func (r *Registry) MarkDelivered(message string) {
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
