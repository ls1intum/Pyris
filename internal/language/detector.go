package language

// This file contains the detection itself. Its constants and its order of steps
// come from langdetect. A change gives other results than the original.

import (
	"regexp"
	"strings"
	"unicode"
)

// languageCount is the number of languages in the bundled data.
const languageCount = 55

// detector contains the bundled data. It is read-only after loading.
type detector struct {
	// languages are the codes in the order of the data.
	languages []string
	// grams maps a sequence of up to three characters to its position in
	// weights. The characters are packed into one number with 21 bits each.
	grams map[uint64]int
	// weights contains the frequency of each sequence in each language.
	weights [][languageCount]float64
	// languageIndex maps a code to its position in languages.
	languageIndex map[string]int
	// latin1Excluded are the characters between 0x80 and 0xFF that count as a
	// space.
	latin1Excluded string
	// cjk maps Chinese characters that say the same about the language to one
	// representative.
	cjk map[rune]rune
	// vietnamese maps a letter and a following accent to a single character.
	vietnamese map[[2]rune]rune
}

// webAddress matches a link.
var webAddress = regexp.MustCompile(`https?://[-_.?&~;+=/#0-9A-Za-z]+`)

// mailAddress matches a mail address.
var mailAddress = regexp.MustCompile(`[-_.0-9A-Za-z]{1,64}@[-_0-9A-Za-z]{1,255}[-_.0-9A-Za-z]{1,255}`)

// extractGrams returns the known sequences of one, two and three characters in
// a text. It reads at most 10000 characters.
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
	// A text in another script often contains English words. Its Latin letters
	// are ignored if there are only a few.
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
		// A word in capital letters is often an abbreviation and says nothing
		// about the language.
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

// isUpper reports whether Python would call the character upper case. Python
// also counts a few symbols, for example Roman numerals.
func isUpper(char rune) bool {
	return unicode.IsUpper(char) || unicode.Is(unicode.Other_Uppercase, char)
}

// normalize replaces a character by the representative of its class. Characters
// that are no letters become a space. All Hangul syllables, for example, count
// as one character, because their presence alone identifies Korean.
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

// classify returns the most probable of the given languages, which are
// positions in [detector.languages].
func (d *detector) classify(grams []int, languages []int) (string, float64) {
	var total [languageCount]float64
	generator := newPythonRandom()
	for range 7 {
		var probability [languageCount]float64
		for i := range languages {
			probability[i] = 1 / float64(len(languages))
		}
		// alpha is a small probability for sequences that a language does not
		// have. Without it, one such sequence would exclude the language.
		alpha := (0.5 + 0.05*generator.gauss()) / 10000
		for i := 0; ; i++ {
			weights := &d.weights[grams[generator.chooseIndex(len(grams))]]
			for j, language := range languages {
				probability[j] *= alpha + weights[language]
			}
			// The probabilities are normalized only at every fifth step. This
			// saves time and happens before the values become too small.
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
