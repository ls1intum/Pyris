package summary

// This file collects the texts for a summary.

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/vector"
)

// rowsByPage groups rows by their page number.
func rowsByPage(rows []vector.Hit) map[int][]vector.Hit {
	grouped := make(map[int][]vector.Hit)
	for _, row := range rows {
		if page, ok := row.Properties["page_number"].(int); ok {
			grouped[page] = append(grouped[page], row)
		}
	}
	return grouped
}

// joinTexts returns the property field of all rows, each on its own line.
func joinTexts(rows []vector.Hit, field string) string {
	var result strings.Builder
	for _, row := range rows {
		if text, ok := row.Properties[field].(string); ok {
			result.WriteString(text)
			result.WriteByte('\n')
		}
	}
	return result.String()
}

// sortByStartTime puts parts of a transcript in the order in which they were
// said. The database returns them in any order.
func sortByStartTime(rows []vector.Hit) {
	slices.SortStableFunc(rows, func(a, b vector.Hit) int {
		first, _ := a.Properties["segment_start_time"].(float64)
		second, _ := b.Properties["segment_start_time"].(float64)
		return cmp.Compare(first, second)
	})
}
