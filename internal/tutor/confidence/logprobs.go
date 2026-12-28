package confidence

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/cases"

	"github.com/ls1intum/Pyris/internal/llm"
)

const TopLogprobs = 10

var foldCase = cases.Fold()

func FromLogprobs(tokens []llm.Logprob) float64 {
	if len(tokens) == 0 {
		return 0
	}
	var hasAlternatives bool
	for _, entry := range tokens {
		if len(entry.TopLogprobs) > 0 {
			hasAlternatives = true
			break
		}
	}
	if !hasAlternatives {
		var sum float64
		for _, token := range tokens {
			sum += token.Logprob
		}
		return ClampProbability(math.Exp(sum / float64(len(tokens))))
	}
	var uncertainty float64
	for _, token := range tokens {
		if score, uncertain := tokenUncertainty(token); uncertain {
			uncertainty = 0.9*uncertainty + score
		}
	}
	return ClampProbability(math.Exp(-uncertainty))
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
