package language

// This file contains the exported part of the detection.

import "strings"

// Sample is a text that has been prepared for the detection. It can be
// classified several times, also in parallel.
type Sample struct {
	// grams are the known character sequences of the text, as positions in
	// [detector.weights].
	grams []int
}

// NewSample prepares a text. Web and mail addresses are removed, because they
// look like English.
func NewSample(text string) Sample {
	if strings.Contains(text, "http") {
		text = webAddress.ReplaceAllString(text, " ")
	}
	if strings.ContainsRune(text, '@') {
		text = mailAddress.ReplaceAllString(text, " ")
	}
	return Sample{grams: sharedDetector().extractGrams(text)}
}

// Detect returns the code of the most probable language, or an empty string if
// the text gives no hint.
func Detect(text string) string {
	code, _ := NewSample(text).Classify()
	return code
}

// Classify returns the most probable language and its probability. If languages
// are given, only these are considered, all with the same chance at the
// beginning. Unknown codes are ignored.
//
// The result is empty if the sample has no known sequence or if no language
// reaches a probability of 0.1.
func (s Sample) Classify(languages ...string) (string, float64) {
	if len(s.grams) == 0 {
		return "", 0
	}
	profiles := sharedDetector()
	var indices [languageCount]int
	var count int
	if len(languages) == 0 {
		for i := range indices {
			indices[i] = i
		}
		count = languageCount
	} else {
		var chosen [languageCount]bool
		for _, code := range languages {
			if index, ok := profiles.languageIndex[code]; ok {
				chosen[index] = true
			}
		}
		for index, included := range chosen {
			if included {
				indices[count] = index
				count++
			}
		}
	}
	if count == 0 {
		return "", 0
	}
	return profiles.classify(s.grams, indices[:count])
}
