package summary

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/vector"
)

func rowsByPage(rows []vector.Hit) map[int][]vector.Hit {
	grouped := make(map[int][]vector.Hit)
	for _, row := range rows {
		if page, ok := row.Properties["page_number"].(int); ok {
			grouped[page] = append(grouped[page], row)
		}
	}
	return grouped
}

func rowText(rows []vector.Hit, field string) string {
	var result strings.Builder
	for _, row := range rows {
		if text, ok := row.Properties[field].(string); ok {
			result.WriteString(text)
			result.WriteByte('\n')
		}
	}
	return result.String()
}

func orderedTranscriptRows(rows []vector.Hit) {
	slices.SortStableFunc(rows, func(a, b vector.Hit) int {
		first, _ := a.Properties["segment_start_time"].(float64)
		second, _ := b.Properties["segment_start_time"].(float64)
		return cmp.Compare(first, second)
	})
}
