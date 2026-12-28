package citation

// This file remembers the sources of one answer.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/ls1intum/Pyris/internal/search/material"
)

// sourceLine matches the line of [SourceIDLine].
var sourceLine = regexp.MustCompile(`Source id: \[src:(\d+)\]\n`)

// Source is a passage that can be cited. Its fields up to End form the citation
// block.
type Source struct {
	// ID counts from 1 in the order in which the model got the sources.
	ID int
	// Type is "L" for a lecture unit and "F" for an FAQ.
	Type string
	// EntityID is the ID of the lecture unit or the FAQ in Artemis.
	EntityID string
	// Page is the position of the slide in the file. It is empty for a video
	// and an FAQ.
	Page string
	// Start and End are whole seconds in the video. They are empty for a slide
	// and an FAQ.
	Start string
	End   string
	// Content is the text of the source. The labels are written from it.
	Content string
	// deliveryText is the text as the model gets it, see
	// [Registry.MarkDelivered].
	deliveryText string
}

// citeBlock returns the citation in the form of Artemis.
func (s Source) citeBlock(label Label) string {
	return fmt.Sprintf("[cite:%s:%s:%s:%s:%s:%s:%s]",
		s.Type, s.EntityID, s.Page, s.Start, s.End, label.Keyword, label.Summary)
}

// Registry gives IDs to the sources of one answer. Tools can use it at the same
// time.
type Registry struct {
	mu sync.Mutex
	// byKey finds the ID of a source that was registered before.
	byKey map[sourceKey]int
	// sources contains the source with the ID n at position n-1.
	sources []Source
	// requireDelivery allows citations only after [Registry.MarkDelivered].
	requireDelivery bool
	// delivered contains the IDs of the sources that the model has read
	// completely.
	delivered map[int]bool
}

// sourceKey identifies a source, so that the same passage gets the same ID in
// every tool result. kind separates IDs of slides, transcripts and FAQs.
type sourceKey struct {
	kind string
	id   string
}

// NewRegistry returns an empty registry. Set requireDelivery if tool results
// can be cut before they reach the model.
func NewRegistry(requireDelivery bool) *Registry {
	return &Registry{
		byKey:           make(map[sourceKey]int),
		requireDelivery: requireDelivery,
		delivered:       make(map[int]bool),
	}
}

// register returns the ID for a source and stores it the first time.
func (r *Registry) register(kind, identity string, source Source) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := sourceKey{kind, identity}
	if id := r.byKey[key]; id != 0 {
		return id
	}
	source.ID = len(r.sources) + 1
	r.byKey[key] = source.ID
	r.sources = append(r.sources, source)
	return source.ID
}

// RegisterPageChunk returns the source ID for a slide, or 0 if it cannot be
// cited because it has no text or no page.
func (r *Registry) RegisterPageChunk(chunk material.Passage) int {
	if chunk.Text == "" || chunk.PageNumber == nil {
		return 0
	}
	return r.register("slide", chunk.UUID, Source{
		Type: "L", EntityID: strconv.Itoa(chunk.LectureUnitID), Page: strconv.Itoa(*chunk.PageNumber),
		Content: chunk.Text, deliveryText: Frame(chunk.Text),
	})
}

// RegisterTranscription returns the source ID for a part of a transcript, or 0
// if it has no text.
func (r *Registry) RegisterTranscription(segment material.Passage) int {
	if segment.Text == "" {
		return 0
	}
	return r.register("transcription", segment.UUID, Source{
		Type: "L", EntityID: strconv.Itoa(segment.LectureUnitID),
		Start: strconv.Itoa(int(segment.SegmentStartTime)), End: strconv.Itoa(int(segment.SegmentEndTime)),
		Content: segment.Text, deliveryText: Frame(segment.Text),
	})
}

// RegisterFAQ returns the source ID for an FAQ, or 0 if it is empty.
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

// Get returns a source by its ID, no matter whether it was delivered.
func (r *Registry) Get(id int) (Source, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id <= 0 || id > len(r.sources) {
		return Source{}, false
	}
	return r.sources[id-1], true
}

// Citable returns a source that the answer may cite. It returns false for an
// invented ID and for a source that the model has not read.
func (r *Registry) Citable(id int) (Source, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id <= 0 || id > len(r.sources) || r.requireDelivery && !r.delivered[id] {
		return Source{}, false
	}
	return r.sources[id-1], true
}

// MarkDelivered looks for sources in a message that was sent to the model and
// allows citations to them.
//
// Only a complete passage counts. If a long tool result was cut in the middle
// of a passage, the model has not read all of it, and a citation could claim
// something that it does not know. A marker inside the text of another passage
// does not count either.
func (r *Registry) MarkDelivered(message string) {
	if !r.requireDelivery || !strings.Contains(message, "Source id: [src:") {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	consumed := 0
	for _, match := range sourceLine.FindAllStringSubmatchIndex(message, -1) {
		id, _ := strconv.Atoi(message[match[2]:match[3]])
		// The line is part of the passage before it.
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
