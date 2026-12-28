package tutor

import (
	_ "embed"
	"encoding/json"
)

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
