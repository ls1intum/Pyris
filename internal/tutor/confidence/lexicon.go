package confidence

// This file loads the words that show uncertainty.

import (
	_ "embed"
	"encoding/json"
)

// lexiconJSON is the file with the words.
//
//go:embed uncertainty-lexicon.json
var lexiconJSON []byte

// lexicon contains English and German words, because courses use both
// languages. The lists have short and frequent words. A long word consists of
// several tokens and would never be found.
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
