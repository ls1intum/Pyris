package language

// This file loads the bundled data.

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"sync"
)

// compressedProfiles contains the frequencies and the character classes of
// langdetect 1.0.9. See NOTICE and LICENSE.
//
//go:embed profiles.json.gz
var compressedProfiles []byte

// sharedDetector returns the detector and loads it at the first call.
var sharedDetector = sync.OnceValue(loadDetector)

// loadDetector unpacks the data. It panics if the data is damaged, because it
// is part of the program.
func loadDetector() *detector {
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
	reader, err := gzip.NewReader(bytes.NewReader(compressedProfiles))
	if err != nil {
		panic(err)
	}
	defer reader.Close()
	if err := json.NewDecoder(reader).Decode(&bundle); err != nil {
		panic(err)
	}
	loaded := detector{
		grams: make(map[uint64]int, 87598), weights: make([][languageCount]float64, 0, 87598),
		latin1Excluded: bundle.Latin1Excluded,
		languageIndex:  make(map[string]int, len(bundle.Profiles)),
		cjk:            make(map[rune]rune, len(bundle.NormalizeCjk)),
		vietnamese:     make(map[[2]rune]rune, len(bundle.NormalizeVietnamese)),
	}
	for i, profile := range bundle.Profiles {
		loaded.languages = append(loaded.languages, profile.Name)
		loaded.languageIndex[profile.Name] = i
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
			index, ok := loaded.grams[key]
			if !ok {
				index = len(loaded.weights)
				loaded.grams[key] = index
				loaded.weights = append(loaded.weights, [languageCount]float64{})
			}
			loaded.weights[index][i] = float64(count) / float64(profile.NWords[width-1])
		}
	}
	for from, to := range bundle.NormalizeCjk {
		loaded.cjk[[]rune(from)[0]] = []rune(to)[0]
	}
	for from, to := range bundle.NormalizeVietnamese {
		parts := []rune(from)
		loaded.vietnamese[[2]rune{parts[0], parts[1]}] = []rune(to)[0]
	}
	return &loaded
}
