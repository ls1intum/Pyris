package slides

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func assessPages(chunks map[int][]string) (float64, []string) {
	if len(chunks) == 0 {
		return 0, []string{"no chunks"}
	}
	kinds := []string{"empty", "thin", "garbled"}
	pages := make([][]int, len(kinds))
	for page, pieces := range chunks {
		text := strings.TrimSpace(strings.Join(pieces, ""))
		switch {
		case text == "":
			pages[0] = append(pages[0], page)
		case utf8.RuneCountInString(text) < 80:
			pages[1] = append(pages[1], page)
		case readableFraction(text) < 0.5:
			pages[2] = append(pages[2], page)
		}
	}
	flags := make([]string, 0, len(kinds))
	bad := 0
	for i, group := range pages {
		if len(group) == 0 {
			continue
		}
		slices.Sort(group)
		numbers := make([]string, len(group))
		for j, page := range group {
			numbers[j] = strconv.Itoa(page)
		}
		flags = append(flags, kinds[i]+" pages: ["+strings.Join(numbers, ", ")+"]")
		bad += len(group)
	}
	score := float64(len(chunks)-bad) / float64(len(chunks))
	return math.RoundToEven(score*10000) / 10000, flags
}

func readableFraction(text string) float64 {
	var count, letters int
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		count++
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			letters++
		}
	}
	if count == 0 {
		return 0
	}
	return float64(letters) / float64(count)
}
