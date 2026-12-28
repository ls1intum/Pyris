package search

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	sourceMarker       = regexp.MustCompile(`\[src:(\d+)\]`)
	brokenSourceMarker = regexp.MustCompile(`[ \t]*\[src:[^\]\n]{0,20}\]?`)
	citeBlock          = regexp.MustCompile(`[ \t]*\[cite:[^\]]*\]?`)
	markerChain        = regexp.MustCompile(`[ \t]*\[src:\d+\](?:[ \t]*\[src:\d+\])*`)
	markdownCode       = regexp.MustCompile("(?s:```.*?(?:```|\\z))|`[^`\n]+`")
	pendingMarker      = regexp.MustCompile(`\[(?:s(?:r(?:c(?::\d*)?)?)?)?\z|\[c(?:i(?:t(?:e(?::[^\]\n]*)?)?)?)?\z`)
)

type CitationLabel struct {
	Keyword string
	Summary string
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
