package answer

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	claimMarkers = regexp.MustCompile(`([.!?]|\$\$) ?((?:\[\d+\])+)`)
	singleMarker = regexp.MustCompile(`\[(\d+)\]`)
)

func rewriteMarkers(text string, rewrite func([]int) []int) string {
	return claimMarkers.ReplaceAllStringFunc(text, func(match string) string {
		start := strings.IndexByte(match, '[')
		markers := match[start:]
		values := make([]int, 0, strings.Count(markers, "["))
		for _, marker := range singleMarker.FindAllStringSubmatch(markers, -1) {
			if id, err := strconv.Atoi(marker[1]); err == nil {
				values = append(values, id)
			}
		}
		var out strings.Builder
		out.WriteString(match[:start])
		for _, id := range rewrite(values) {
			out.WriteByte('[')
			out.WriteString(strconv.Itoa(id))
			out.WriteByte(']')
		}
		return out.String()
	})
}

func ReadingOrder(answer string, used map[int]bool) []int {
	order := make([]int, 0, len(used))
	seen := make(map[int]bool, len(used))
	for _, chain := range claimMarkers.FindAllString(answer, -1) {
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
