package language

import (
	"regexp"
	"strings"
	"unicode"
)

const languageCount = 55

type detector struct {
	languages      []string
	grams          map[uint64]int
	weights        [][languageCount]float64
	languageIndex  map[string]int
	latin1Excluded string
	cjk            map[rune]rune
	vietnamese     map[[2]rune]rune
}

var webAddress = regexp.MustCompile(`https?://[-_.?&~;+=/#0-9A-Za-z]+`)

var mailAddress = regexp.MustCompile(`[-_.0-9A-Za-z]{1,64}@[-_0-9A-Za-z]{1,255}[-_.0-9A-Za-z]{1,255}`)

func (d *detector) extractGrams(text string) []int {
	runes := []rune(text)
	cleaned := make([]rune, 0, min(len(runes), 10000))
	latin, nonLatin := 0, 0
	for i := 0; i < len(runes) && len(cleaned) < 10000; i++ {
		char := runes[i]
		if i+1 < len(runes) {
			if normalized, ok := d.vietnamese[[2]rune{char, runes[i+1]}]; ok {
				char = normalized
				i++
			}
		}
		cleaned = append(cleaned, char)
		if char >= 'A' && char <= 'z' {
			latin++
		} else if char >= 0x300 && (char < 0x1e00 || char > 0x1eff) {
			nonLatin++
		}
	}
	cleanLatin := latin*2 < nonLatin
	grams := make([]int, 0, len(cleaned)*3)
	const runeMask = 1<<21 - 1
	var masks = [...]uint64{runeMask, 1<<42 - 1, 1<<63 - 1}
	var key uint64 = ' '
	last := ' '
	width := 1
	capitalWord := false
	for _, char := range cleaned {
		if cleanLatin && char >= 'A' && char <= 'z' {
			continue
		}
		char = d.normalize(char)
		if last == ' ' {
			key, width, capitalWord = ' ', 1, false
			if char == ' ' {
				continue
			}
		}
		key = (key<<21 | uint64(char)) & masks[2]
		width = min(width+1, 3)
		if isUpper(char) {
			if isUpper(last) {
				capitalWord = true
			}
		} else {
			capitalWord = false
		}
		last = char
		if capitalWord {
			continue
		}
		for i := 0; i < width; i++ {
			gram := key & masks[i]
			if gram != ' ' {
				if index, ok := d.grams[gram]; ok {
					grams = append(grams, index)
				}
			}
		}
	}
	return grams
}

func isUpper(char rune) bool {
	return unicode.IsUpper(char) || unicode.Is(unicode.Other_Uppercase, char)
}

func (d *detector) normalize(char rune) rune {
	switch {
	case char <= 0x7f:
		if char < 'A' || char > 'z' || char > 'Z' && char < 'a' {
			return ' '
		}
	case char <= 0xff:
		if strings.ContainsRune(d.latin1Excluded, char) {
			return ' '
		}
	case char == 0x0219:
		return 0x015f
	case char == 0x021b:
		return 0x0163
	case char == 0x06cc:
		return 0x064a
	case char >= 0x1ea0 && char <= 0x1eff:
		return 0x1ec3
	case char >= 0x2000 && char <= 0x206f:
		return ' '
	case char >= 0x3040 && char <= 0x309f:
		return 0x3042
	case char >= 0x30a0 && char <= 0x30ff:
		return 0x30a2
	case char >= 0x3100 && char <= 0x312f || char >= 0x31a0 && char <= 0x31bf:
		return 0x3105
	case char >= 0x4e00 && char <= 0x9fff:
		if normalized, ok := d.cjk[char]; ok {
			return normalized
		}
	case char >= 0xac00 && char <= 0xd7af:
		return 0xac00
	}
	return char
}

func (d *detector) classify(grams []int, languages []int) (string, float64) {
	var total [languageCount]float64
	generator := newPythonRandom()
	for range 7 {
		var probability [languageCount]float64
		for i := range languages {
			probability[i] = 1 / float64(len(languages))
		}
		alpha := (0.5 + 0.05*generator.gauss()) / 10000
		for i := 0; ; i++ {
			weights := &d.weights[grams[generator.chooseIndex(len(grams))]]
			for j, language := range languages {
				probability[j] *= alpha + weights[language]
			}
			if i%5 != 0 {
				continue
			}
			var sum float64
			for _, value := range probability[:len(languages)] {
				sum += value
			}
			var highest float64
			for j := range languages {
				probability[j] /= sum
				highest = max(highest, probability[j])
			}
			if highest > 0.99999 || i >= 1000 {
				break
			}
		}
		for j := range languages {
			total[j] += probability[j] / 7
		}
	}
	winner := 0
	for i := range languages {
		if total[i] > total[winner] {
			winner = i
		}
	}
	if total[winner] <= 0.1 {
		return "", 0
	}
	return d.languages[languages[winner]], total[winner]
}
