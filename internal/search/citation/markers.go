package citation

// This file finds and replaces markers in an answer.

import (
	"regexp"
	"strconv"
	"strings"
)

// Patterns for markers. Models do not always write them correctly.
var (
	// sourceMarker matches a correct marker.
	sourceMarker = regexp.MustCompile(`\[src:(\d+)\]`)
	// brokenSourceMarker matches everything that begins like a marker, also
	// with a wrong ID or without its end.
	brokenSourceMarker = regexp.MustCompile(`[ \t]*\[src:[^\]\n]{0,20}\]?`)
	// citeBlock matches a finished citation. A model can copy one from an
	// earlier answer. It would be a link that nobody has checked, so it is
	// removed.
	citeBlock = regexp.MustCompile(`[ \t]*\[cite:[^\]]*\]?`)
	// markerChain matches several markers in a row with the spaces before them.
	markerChain = regexp.MustCompile(`[ \t]*\[src:\d+\](?:[ \t]*\[src:\d+\])*`)
	// markdownCode matches code in a line and code blocks, also a block that is
	// not closed yet.
	markdownCode = regexp.MustCompile("(?s:```.*?(?:```|\\z))|`[^`\n]+`")
	// pendingMarker matches the beginning of a marker at the end of a draft.
	pendingMarker = regexp.MustCompile(`\[(?:s(?:r(?:c(?::\d*)?)?)?)?\z|\[c(?:i(?:t(?:e(?::[^\]\n]*)?)?)?)?\z`)
)

// Label is the text that Artemis shows for a citation.
type Label struct {
	// Keyword is one or two words for the link itself.
	Keyword string
	// Summary explains the source in a sentence.
	Summary string
}

// mapProse applies transform to all parts of a Markdown text that are not code.
func mapProse(text string, transform func(string) string) string {
	var out strings.Builder
	last := 0
	for _, span := range markdownCode.FindAllStringIndex(text, -1) {
		out.WriteString(transform(text[last:span[0]]))
		out.WriteString(text[span[0]:span[1]])
		last = span[1]
	}
	out.WriteString(transform(text[last:]))
	return out.String()
}

// stripCiteBlocks removes finished citations.
func stripCiteBlocks(text string) string { return citeBlock.ReplaceAllString(text, "") }

// StripSourceMarkers removes all markers and citations from a text.
func StripSourceMarkers(text string) string {
	return mapProse(stripCiteBlocks(text), func(prose string) string {
		return brokenSourceMarker.ReplaceAllString(markerChain.ReplaceAllString(prose, ""), "")
	})
}

// CitedIDs returns the IDs of the sources that a text cites, in the order of
// their first use. IDs that the model has invented are left out.
func CitedIDs(text string, registry *Registry) []int {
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

// Render replaces the markers by citation blocks in the form that Artemis
// expects. labels contains the text for each ID, a missing one leaves the
// fields empty. Repeated and invented markers are removed.
func Render(text string, registry *Registry, labels map[int]Label) string {
	return mapProse(stripCiteBlocks(text), func(prose string) string {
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

// CleanDraft returns a draft as the user may see it: without markers and
// without the beginning of a marker that is still being written.
func CleanDraft(text string) string {
	draft := StripSourceMarkers(text)
	spans := markdownCode.FindAllStringIndex(draft, -1)
	// The draft ends inside code. Nothing there is a marker.
	if len(spans) > 0 && spans[len(spans)-1][1] == len(draft) {
		return draft
	}
	return pendingMarker.ReplaceAllString(draft, "")
}
