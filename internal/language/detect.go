// Package language detects the language of prose with Iris’s bundled langdetect profiles.
package language

import "strings"

// Sample contains the character n-grams used to classify one text.
type Sample struct {
	grams []int
}

// Prepare finds n-grams once for classification with different language priors.
func NewSample(text string) Sample {
	if strings.Contains(text, "http") {
		text = webAddress.ReplaceAllString(text, " ")
	}
	if strings.ContainsRune(text, '@') {
		text = mailAddress.ReplaceAllString(text, " ")
	}
	return Sample{grams: sharedDetector().extractGrams(text)}
}

// Detect returns the best language code, or an empty string when the sample
// has no detectable language. It uses langdetect's default 0.1 threshold.
func Detect(text string) string {
	code, _ := NewSample(text).Classify()
	return code
}

// Classify returns the most probable language and its confidence. With
// language codes specified, the initial probability is uniform over those
// languages, and zero for the other profiles.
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
