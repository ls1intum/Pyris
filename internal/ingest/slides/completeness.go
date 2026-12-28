package slides

import (
	"maps"

	"github.com/ls1intum/Pyris/internal/language"
	"github.com/ls1intum/Pyris/internal/vector"
)

var Properties = []string{
	"page_number", "attachment_version", "ingestion_run_id", "display_page_number", "course_language",
	"page_text_content", "hidden_until",
}

func IsComplete(rows []vector.Hit, pageCount, attachmentVersion int, expectedLanguage string, expectedCounts map[int]int, countsKnown bool) (bool, []int) {
	if len(rows) == 0 || pageCount == 0 {
		return false, nil
	}
	chunkCounts := make(map[int]int)
	displayNumbers := make([]int, pageCount)
	runID := rows[0].Properties["ingestion_run_id"]
	languageCode := language.ParseCode(expectedLanguage)
	for _, row := range rows {
		rowProperties := row.Properties
		page, _ := rowProperties["page_number"].(int)
		storedLanguage, _ := rowProperties["course_language"].(string)
		number, hasNumber := rowProperties["display_page_number"].(int)
		if page < 1 || page > pageCount || rowProperties["attachment_version"] != attachmentVersion || languageCode == "" ||
			language.ParseCode(storedLanguage) != languageCode || rowProperties["ingestion_run_id"] != runID || !hasNumber {
			return false, nil
		}
		if chunkCounts[page] > 0 && displayNumbers[page-1] != number {
			return false, nil
		}
		chunkCounts[page]++
		displayNumbers[page-1] = number
	}
	return len(chunkCounts) == pageCount && (!countsKnown || maps.Equal(chunkCounts, expectedCounts)), displayNumbers
}
