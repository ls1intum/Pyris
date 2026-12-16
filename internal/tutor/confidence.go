package tutor

import (
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ls1intum/Pyris/internal/llm"
	"golang.org/x/text/cases"
)

const defaultTopLogprobs = 10

//go:embed prompts/uncertainty-lexicon.json
var lexiconJSON []byte

// The English and German lists come from Python uncertainty_lexicon.py.
var lexicon = func() struct {
	Antonyms    map[string][]string
	Speculative []string
	Negators    []string
	Stems       []string
	Prefixes    []string
} {
	var words struct {
		Antonyms    map[string][]string
		Speculative []string
		Negators    []string
		Stems       []string
		Prefixes    []string
	}
	if err := json.Unmarshal(lexiconJSON, &words); err != nil {
		panic(err)
	}
	return words
}()

var (
	foldCase         = cases.Fold()
	modelSizePattern = regexp.MustCompile(`(?i)(\d+)\s*b\b`)
	answerPrefix     = regexp.MustCompile(`(?i)^(?:answer|guess)\s*:\s*`)
	probabilityLine  = regexp.MustCompile(`(?i)(?:probability|confidence|p)\s*:\s*(-?\d+(?:\.\d+)?)(\s*%)?`)
)

func isLargeModel(id string) bool {
	lower := strings.ToLower(id)
	for _, family := range []string{"gpt-4", "gpt-5", "gpt-oss", "qwen3.8"} {
		if strings.Contains(lower, family) {
			return true
		}
	}
	for _, size := range modelSizePattern.FindAllStringSubmatch(lower, -1) {
		if parameters, err := strconv.Atoi(size[1]); err == nil && parameters >= 32 {
			return true
		}
	}
	return false
}

func parseConfidence(answer string) (string, float64) {
	lines := splitLines(strings.TrimSpace(answer))
	for i := len(lines) - 1; i >= 0; i-- {
		if match := probabilityLine.FindStringSubmatch(lines[i]); len(match) > 0 {
			probability, _ := strconv.ParseFloat(match[1], 64)
			if strings.TrimSpace(match[2]) == "%" {
				probability /= 100
			}
			for j := range i {
				lines[j] = strings.TrimRight(lines[j], lineTerminators)
			}
			if text := strings.TrimSpace(answerPrefix.ReplaceAllString(strings.Join(lines[:i], "\n"), "")); text != "" {
				return text, unitInterval(probability)
			}
			return answer, unitInterval(probability)
		}
	}
	return answer, 0
}

func unitInterval(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return max(0, min(1, v))
}

func logprobConfidence(entries []llm.Logprob) float64 {
	if len(entries) == 0 {
		return 0
	}
	var rich bool
	for _, entry := range entries {
		if len(entry.TopLogprobs) > 0 {
			rich = true
			break
		}
	}
	if !rich {
		var sum float64
		for _, token := range entries {
			sum += token.Logprob
		}
		return unitInterval(math.Exp(sum / float64(len(entries))))
	}
	var uncertainty float64
	for _, token := range entries {
		if score, uncertain := tokenUncertainty(token); uncertain {
			uncertainty = 0.9*uncertainty + score
		}
	}
	return unitInterval(math.Exp(-uncertainty))
}

func normalizeToken(text string) string {
	text = strings.TrimSpace(text)
	for _, marker := range []string{"Ġ", "▁", "##"} {
		text = strings.TrimPrefix(text, marker)
	}
	return foldCase.String(strings.TrimFunc(strings.TrimSpace(text), unicode.IsPunct))
}

func areAntonyms(chosen, candidate string) bool {
	if chosen == "" || candidate == "" || chosen == candidate {
		return false
	}
	if slices.Contains(lexicon.Antonyms[chosen], candidate) {
		return true
	}
	for _, prefix := range lexicon.Prefixes {
		if candidate == prefix+chosen && slices.Contains(lexicon.Stems, chosen) ||
			chosen == prefix+candidate && slices.Contains(lexicon.Stems, candidate) {
			return true
		}
	}
	return slices.Contains(lexicon.Negators, candidate) && !slices.Contains(lexicon.Negators, chosen)
}

func tokenUncertainty(token llm.Logprob) (float64, bool) {
	chosen := normalizeToken(token.Token)
	if chosen == "" {
		return 0, false
	}
	synonym := math.Exp(token.Logprob)
	var antonym, speculative float64
	for _, alternative := range token.TopLogprobs {
		if alternative.Token == token.Token {
			continue
		}
		candidate := normalizeToken(alternative.Token)
		switch {
		case candidate == "":
		case candidate == chosen:
			synonym += math.Exp(alternative.Logprob)
		case areAntonyms(chosen, candidate):
			antonym += math.Exp(alternative.Logprob)
		case slices.Contains(lexicon.Speculative, candidate):
			speculative += math.Exp(alternative.Logprob)
		}
	}
	if antonym == 0 && speculative == 0 {
		return 0, false
	}
	ratio := (antonym + 0.3*speculative) / max(synonym, 1e-9)
	return 2 * (1/(1+math.Exp(-ratio)) - 0.5), true
}
