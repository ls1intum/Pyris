// Package language detects the language of prose with Iris’s bundled langdetect profiles.
package language

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"math"
	"math/bits"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

const languageCount = 55

// The profiles and Unicode equivalence classes are bundled from langdetect
// 1.0.9. See NOTICE and LICENSE.
//
//go:embed profiles.json.gz
var compressedLanguageProfiles []byte

// The detector state is read-only once loaded; each answer has its own trials.
var languageProfiles = sync.OnceValue(loadLanguageProfiles)

type languageDetector struct {
	languages      []string
	grams          map[uint64]int
	weights        [][languageCount]float64
	languageIndex  map[string]int
	latin1Excluded string
	cjk            map[rune]rune
	vietnamese     map[[2]rune]rune
}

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

var webAddress = regexp.MustCompile(`https?://[-_.?&~;+=/#0-9A-Za-z]+`)

var mailAddress = regexp.MustCompile(`[-_.0-9A-Za-z]{1,64}@[-_0-9A-Za-z]{1,255}[-_.0-9A-Za-z]{1,255}`)

func (d *languageDetector) extractGrams(text string) []int {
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

func (d *languageDetector) normalize(char rune) rune {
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

// Sample contains the character n-grams used to classify one text.
type Sample struct {
	grams []int
}

// Prepare finds n-grams once for classification with different language priors.
func Prepare(text string) Sample {
	if strings.Contains(text, "http") {
		text = webAddress.ReplaceAllString(text, " ")
	}
	if strings.ContainsRune(text, '@') {
		text = mailAddress.ReplaceAllString(text, " ")
	}
	return Sample{grams: languageProfiles().extractGrams(text)}
}

// Detect returns the best language code, or an empty string when the sample
// has no detectable language. It uses langdetect's default 0.1 threshold.
func Detect(text string) string {
	code, _ := Prepare(text).Classify()
	return code
}

// Classify returns the most probable language and its confidence. With
// language codes specified, the initial probability is uniform over those
// languages, and zero for the other profiles.
func (s Sample) Classify(only ...string) (string, float64) {
	if len(s.grams) == 0 {
		return "", 0
	}
	d := languageProfiles()
	var indices [languageCount]int
	var count int
	if len(only) == 0 {
		for i := range indices {
			indices[i] = i
		}
		count = languageCount
	} else {
		var chosen [languageCount]bool
		for _, code := range only {
			if index, ok := d.languageIndex[code]; ok {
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
	return d.detect(s.grams, indices[:count])
}

func (d *languageDetector) detect(grams []int, languages []int) (string, float64) {
	var total [languageCount]float64
	random := newLanguageRandom()
	for range 7 {
		var probability [languageCount]float64
		for i := range languages {
			probability[i] = 1 / float64(len(languages))
		}
		alpha := (0.5 + 0.05*random.gauss()) / 10000
		for i := 0; ; i++ {
			weights := &d.weights[grams[random.choice(len(grams))]]
			for j, language := range languages {
				probability[j] *= alpha + weights[language]
			}
			if i%5 != 0 {
				continue
			}
			var sum float64
			for _, p := range probability[:len(languages)] {
				sum += p
			}
			var maxP float64
			for j := range languages {
				probability[j] /= sum
				maxP = max(maxP, probability[j])
			}
			if maxP > 0.99999 || i >= 1000 {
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

// languageRandom reproduces Python Random(0) so the detector's confidence
// cutoff can be compared on the same samples as the reference implementation.
// It uses MT19937 with the single-word seed initialization used by CPython.
type languageRandom struct {
	state       [624]uint32
	index       int
	gaussNext   float64
	gaussCached bool
}

func newLanguageRandom() languageRandom {
	r := languageRandom{index: 624}
	r.state[0] = 19650218
	for i := 1; i < len(r.state); i++ {
		n := r.state[i-1]
		r.state[i] = 1812433253*(n^(n>>30)) + uint32(i)
	}
	i := 1
	for range 624 {
		n := r.state[i-1]
		r.state[i] ^= (n ^ (n >> 30)) * 1664525
		i++
		if i == 624 {
			r.state[0], i = r.state[623], 1
		}
	}
	for range 623 {
		n := r.state[i-1]
		r.state[i] = (r.state[i] ^ (n^(n>>30))*1566083941) - uint32(i)
		i++
		if i == 624 {
			r.state[0], i = r.state[623], 1
		}
	}
	r.state[0] = 0x80000000
	return r
}

func (r *languageRandom) uint32() uint32 {
	if r.index == 624 {
		for i := range r.state {
			y := r.state[i]&0x80000000 | r.state[(i+1)%624]&0x7fffffff
			r.state[i] = r.state[(i+397)%624] ^ y>>1
			if y&1 == 1 {
				r.state[i] ^= 0x9908b0df
			}
		}
		r.index = 0
	}
	y := r.state[r.index]
	r.index++
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	return y ^ y>>18
}

func (r *languageRandom) float64() float64 {
	a, b := uint64(r.uint32()>>5), uint64(r.uint32()>>6)
	return float64(a<<26|b) / (1 << 53)
}

func (r *languageRandom) choice(limit int) int {
	shift := 32 - bits.Len(uint(limit))
	for {
		index := int(r.uint32() >> shift)
		if index < limit {
			return index
		}
	}
}

func (r *languageRandom) gauss() float64 {
	if r.gaussCached {
		r.gaussCached = false
		return r.gaussNext
	}
	angle := 2 * math.Pi * r.float64()
	radius := math.Sqrt(-2 * math.Log(1-r.float64()))
	r.gaussCached, r.gaussNext = true, math.Sin(angle)*radius
	return math.Cos(angle) * radius
}
