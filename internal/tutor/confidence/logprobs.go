package confidence

// This file calculates the confidence from the probabilities of the words.

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/cases"

	"github.com/ls1intum/Pyris/internal/llm"
)

// TopLogprobs is the number of alternatives to request for each word.
const TopLogprobs = 10

// foldCase makes upper and lower case equal.
var foldCase = cases.Fold()

// FromLogprobs returns the confidence from 0 to 1. The order of the tokens must
// be that of the answer.
//
// An answer is uncertain where the model nearly said the opposite. Each token
// with an opposite or a doubting word among its alternatives adds to the
// uncertainty, and tokens at the end count more. An answer without such tokens
// has the confidence 1.
//
// Some providers return no alternatives. The average probability of the tokens
// is used then.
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
		// Every uncertain token reduces the weight of all earlier ones by a
		// tenth.
		if score, uncertain := tokenUncertainty(token); uncertain {
			uncertainty = 0.9*uncertainty + score
		}
	}
	return ClampProbability(math.Exp(-uncertainty))
}

// normalizeToken returns the word in a token in lower case. Tokenizers mark the
// beginning or the continuation of a word with special characters.
func normalizeToken(text string) string {
	text = strings.TrimSpace(text)
	for _, marker := range []string{"Ġ", "▁", "##"} {
		text = strings.TrimPrefix(text, marker)
	}
	return foldCase.String(strings.TrimFunc(strings.TrimSpace(text), unicode.IsPunct))
}

// areAntonyms reports whether two words contradict each other: as a pair in the
// list, by a prefix such as "un", or because only candidate is a negation.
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

// tokenUncertainty returns the uncertainty of one token, from 0 to nearly 1.
// The second result is false if the alternatives do not contradict it.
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
	// A doubting word such as "maybe" counts less than the opposite. The
	// numbers are those of the paper.
	ratio := (antonym + 0.3*speculative) / max(synonym, 1e-9)
	// The function in the paper begins at 0.5, so a tiny ratio would already
	// count. This one begins at 0.
	return 2 * (1/(1+math.Exp(-ratio)) - 0.5), true
}
