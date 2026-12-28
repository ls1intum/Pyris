package language

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"sync"
)

// The profiles and Unicode equivalence classes are bundled from langdetect
// 1.0.9. See NOTICE and LICENSE.
//
//go:embed profiles.json.gz
var compressedLanguageProfiles []byte

// The detector state is read-only once loaded; each answer has its own trials.
var languageProfiles = sync.OnceValue(loadLanguageProfiles)

func loadLanguageProfiles() *languageDetector {
	var bundle struct {
		Profiles []struct {
			Name   string
			Freq   map[string]int
			NWords [3]int `json:"n_words"`
		}
		Latin1Excluded      string
		NormalizeCjk        map[string]string
		NormalizeVietnamese map[string]string
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressedLanguageProfiles))
	if err != nil {
		panic(err)
	}
	defer reader.Close()
	if err := json.NewDecoder(reader).Decode(&bundle); err != nil {
		panic(err)
	}
	detector := languageDetector{
		grams: make(map[uint64]int, 87598), weights: make([][languageCount]float64, 0, 87598),
		latin1Excluded: bundle.Latin1Excluded,
		languageIndex:  make(map[string]int, len(bundle.Profiles)),
		cjk:            make(map[rune]rune, len(bundle.NormalizeCjk)),
		vietnamese:     make(map[[2]rune]rune, len(bundle.NormalizeVietnamese)),
	}
	for i, profile := range bundle.Profiles {
		detector.languages = append(detector.languages, profile.Name)
		detector.languageIndex[profile.Name] = i
		for gram, count := range profile.Freq {
			var key uint64
			var width int
			for _, char := range gram {
				key = key<<21 | uint64(char)
				width++
			}
			if width < 1 || width > 3 {
				continue
			}
			index, ok := detector.grams[key]
			if !ok {
				index = len(detector.weights)
				detector.grams[key] = index
				detector.weights = append(detector.weights, [languageCount]float64{})
			}
			detector.weights[index][i] = float64(count) / float64(profile.NWords[width-1])
		}
	}
	for from, to := range bundle.NormalizeCjk {
		detector.cjk[[]rune(from)[0]] = []rune(to)[0]
	}
	for from, to := range bundle.NormalizeVietnamese {
		parts := []rune(from)
		detector.vietnamese[[2]rune{parts[0], parts[1]}] = []rune(to)[0]
	}
	return &detector
}
