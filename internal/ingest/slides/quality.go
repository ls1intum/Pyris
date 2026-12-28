package slides

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func assessPages(chunksByPage map[int][]string) (float64, []string) {
	if len(chunksByPage) == 0 {
		return 0, []string{"no chunks"}
	}
	kinds := []string{"empty", "thin", "garbled"}
	flaggedPages := make([][]int, len(kinds))
	for page, chunks := range chunksByPage {
		text := strings.TrimSpace(strings.Join(chunks, ""))
		switch {
		case text == "":
			flaggedPages[0] = append(flaggedPages[0], page)
		case utf8.RuneCountInString(text) < 80:
			flaggedPages[1] = append(flaggedPages[1], page)
		case readableFraction(text) < 0.5:
			flaggedPages[2] = append(flaggedPages[2], page)
		}
	}
	flags := make([]string, 0, len(kinds))
	flaggedCount := 0
	for i, group := range flaggedPages {
		if len(group) == 0 {
			continue
		}
		slices.Sort(group)
		numbers := make([]string, len(group))
		for j, page := range group {
			numbers[j] = strconv.Itoa(page)
		}
		flags = append(flags, kinds[i]+" pages: ["+strings.Join(numbers, ", ")+"]")
		flaggedCount += len(group)
	}
	score := float64(len(chunksByPage)-flaggedCount) / float64(len(chunksByPage))
	return math.RoundToEven(score*10000) / 10000, flags
}

func readableFraction(text string) float64 {
	var characterCount, readableCount int
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		characterCount++
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			readableCount++
		}
	}
	if characterCount == 0 {
		return 0
	}
	return float64(readableCount) / float64(characterCount)
}
