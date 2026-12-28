package answer

// This file finds and changes the numbers of the sources.

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Patterns for the numbers.
var (
	// claimCitation matches numbers behind the end of a sentence or a formula.
	// A number at another place, for example in "matrix[1][2]", is part of the
	// text.
	claimCitation = regexp.MustCompile(`([.!?]|\$\$) ?((?:\[\d+\])+)`)
	// singleMarker matches one number.
	singleMarker = regexp.MustCompile(`\[(\d+)\]`)
)

// rewriteMarkers replaces each group of numbers by the result of rewrite.
func rewriteMarkers(text string, rewrite func([]int) []int) string {
	return claimCitation.ReplaceAllStringFunc(text, func(match string) string {
		start := strings.IndexByte(match, '[')
		markers := match[start:]
		ids := make([]int, 0, strings.Count(markers, "["))
		for _, marker := range singleMarker.FindAllStringSubmatch(markers, -1) {
			if id, err := strconv.Atoi(marker[1]); err == nil {
				ids = append(ids, id)
			}
		}
		var out strings.Builder
		out.WriteString(match[:start])
		for _, id := range rewrite(ids) {
			out.WriteByte('[')
			out.WriteString(strconv.Itoa(id))
			out.WriteByte(']')
		}
		return out.String()
	})
}

// ReadingOrder returns the used sources in the order in which a reader meets
// them. used contains positions that start at 0. Sources without a number in
// the text come last.
func ReadingOrder(answer string, used map[int]bool) []int {
	order := make([]int, 0, len(used))
	seen := make(map[int]bool, len(used))
	for _, chain := range claimCitation.FindAllString(answer, -1) {
		for _, marker := range singleMarker.FindAllStringSubmatch(chain, -1) {
			id, err := strconv.Atoi(marker[1])
			if err == nil && used[id-1] && !seen[id-1] {
				order = append(order, id-1)
				seen[id-1] = true
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(used)) {
		if !seen[id] {
			order = append(order, id)
		}
	}
	return order
}

// RenumberMarkers gives the sources new numbers according to order, so that the
// first one in the text is 1. Numbers of other sources are removed.
func RenumberMarkers(answer string, order []int) string {
	renumber := make(map[int]int, len(order))
	for i, old := range order {
		renumber[old+1] = i + 1
	}
	return rewriteMarkers(answer, func(ids []int) []int {
		next := ids[:0]
		for _, id := range ids {
			if newID, ok := renumber[id]; ok {
				next = append(next, newID)
			}
		}
		return next
	})
}
