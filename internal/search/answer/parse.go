package answer

// This file separates the answer from the rest of the output.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NoAnswer is what the prompt tells the model to write if the sources do not
// answer the question.
const NoAnswer = "!none!"

// Patterns for things that do not belong in an answer.
var (
	// repeatedHeader matches a part of the heading that the prompt puts above
	// course information. Models repeat it as if it was part of the name.
	repeatedHeader = regexp.MustCompile(`\s*[—-]\s*Course information\b`)
	// trailingSources matches a list of sources at the end of the text.
	trailingSources = regexp.MustCompile(`(?i)\s*used[_ ]?sources\s*:?\s*\[([^\]]*)\]\s*\.?\s*$`)
	// rejectedAnswer matches phrases with which a model says in its own words
	// that it has no answer.
	rejectedAnswer = regexp.MustCompile(`(?i)not (?:covered|mentioned|discussed|found|available|provided|present|included)|not (?:in|part of) the (?:course|lecture|material|content|slides)|no (?:mention|reference|explanation|definition|description|information)|does not (?:cover|mention|discuss|provide|include|contain|address)|can(?:not|['’]t) (?:answer|find|provide|address)`)
	// digits matches one number in such a list.
	digits = regexp.MustCompile(`\d+`)
)

// withoutCodeFence removes a code block around the whole answer if it contains
// JSON or a refusal. Any other code block belongs to the answer.
func withoutCodeFence(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "```") {
		return raw
	}
	body := strings.TrimSpace(strings.TrimSuffix(raw[3:], "```"))
	if strings.HasPrefix(body, "json\n") || strings.HasPrefix(body, "json\r") {
		return strings.TrimSpace(body[4:])
	}
	if strings.HasPrefix(body, "{") || strings.HasPrefix(strings.ToLower(body), NoAnswer) {
		return body
	}
	return raw
}

// IsRefusal reports whether the model followed the instruction and wrote
// [NoAnswer]. The word can also come after a text that the model has started
// before.
func IsRefusal(raw string) bool {
	cleaned := strings.ToLower(withoutCodeFence(raw))
	cleaned = strings.TrimSpace(strings.TrimRight(cleaned, "."))
	return strings.HasPrefix(cleaned, NoAnswer) || strings.HasSuffix(cleaned, NoAnswer)
}

// Parse returns the text of an answer and the positions of the used sources,
// which start at 0. sourceCount is the number of sources in the prompt. The
// text is empty if there is no answer, or if it names no source.
func Parse(raw string, sourceCount int) (string, map[int]bool) {
	if IsRefusal(raw) {
		return "", nil
	}
	cleaned := withoutCodeFence(raw)
	text, claimedSources := splitAnswer(cleaned, sourceCount)
	text = repeatedHeader.ReplaceAllString(text, "")

	// Numbers in the text count more than a list. This holds even if all of
	// them are wrong: a list must not give support to a statement whose own
	// source does not exist.
	if claimCitation.MatchString(text) {
		claimedSources = make(map[int]bool)
		text = rewriteMarkers(text, func(ids []int) []int {
			kept := make([]int, 0, len(ids))
			previous := 0
			for _, id := range ids {
				if id >= 1 && id <= sourceCount && id != previous {
					kept = append(kept, id)
					claimedSources[id-1] = true
					previous = id
				}
			}
			return kept
		})
	}
	text = strings.TrimRightFunc(trailingSources.ReplaceAllString(text, ""), unicode.IsSpace)
	// A short text with a typical phrase is a refusal. A long answer can
	// contain the same phrase in a useful sentence.
	if len(claimedSources) == 0 || utf8.RuneCountInString(text) < 120 && rejectedAnswer.MatchString(text) {
		return "", claimedSources
	}
	return text, claimedSources
}

// splitAnswer returns the text and the sources that are listed outside of it,
// either in JSON or in a line at the end.
func splitAnswer(cleaned string, sourceCount int) (string, map[int]bool) {
	record := parseAnswerJSON(cleaned)
	if record == nil {
		first, last := strings.IndexByte(cleaned, '{'), strings.LastIndexByte(cleaned, '}')
		if first >= 0 && last > first {
			record = parseAnswerJSON(cleaned[first : last+1])
		}
	}
	used := make(map[int]bool)
	if record != nil {
		var text string
		_ = json.Unmarshal(record["answer"], &text)
		var indices []json.RawMessage
		if json.Unmarshal(record["used_sources"], &indices) == nil {
			for _, raw := range indices {
				id, err := strconv.Atoi(string(raw))
				if err == nil && id >= 1 && id <= sourceCount {
					used[id-1] = true
				}
			}
		}
		return text, used
	}
	if match := trailingSources.FindStringSubmatchIndex(cleaned); match != nil {
		for _, raw := range digits.FindAllString(cleaned[match[2]:match[3]], -1) {
			if id, err := strconv.Atoi(raw); err == nil && id >= 1 && id <= sourceCount {
				used[id-1] = true
			}
		}
		return strings.TrimRightFunc(cleaned[:match[0]], unicode.IsSpace), used
	}
	return cleaned, used
}

// parseAnswerJSON returns the fields of a JSON object, or nil. If the text is
// no valid JSON, it tries again with doubled backslashes, because models forget
// to escape them in formulas.
func parseAnswerJSON(raw string) map[string]json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &object) == nil {
		return object
	}
	var repaired strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			next := raw[i+1]
			if strings.ContainsRune("\\\"/", rune(next)) {
				repaired.WriteByte(raw[i])
				repaired.WriteByte(next)
				i++
				continue
			}
			repaired.WriteByte('\\')
		}
		repaired.WriteByte(raw[i])
	}
	object = nil
	if json.Unmarshal([]byte(repaired.String()), &object) == nil {
		return object
	}
	return nil
}
