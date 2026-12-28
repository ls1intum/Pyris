package answer

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const NoAnswer = "!none!"

var (
	repeatedHeader  = regexp.MustCompile(`\s*[—-]\s*Course information\b`)
	trailingSources = regexp.MustCompile(`(?i)\s*used[_ ]?sources\s*:?\s*\[([^\]]*)\]\s*\.?\s*$`)
	rejectedAnswer  = regexp.MustCompile(`(?i)not (?:covered|mentioned|discussed|found|available|provided|present|included)|not (?:in|part of) the (?:course|lecture|material|content|slides)|no (?:mention|reference|explanation|definition|description|information)|does not (?:cover|mention|discuss|provide|include|contain|address)|can(?:not|['’]t) (?:answer|find|provide|address)`)
	digits          = regexp.MustCompile(`\d+`)
)

func withoutCodeFence(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "```") {
		return raw
	}
	// Legacy JSON may come wrapped in a fence. Leave actual Markdown code
	// fences in a plain-text answer intact.
	body := strings.TrimSpace(strings.TrimSuffix(raw[3:], "```"))
	if strings.HasPrefix(body, "json\n") || strings.HasPrefix(body, "json\r") {
		return strings.TrimSpace(body[4:])
	}
	if strings.HasPrefix(body, "{") || strings.HasPrefix(strings.ToLower(body), NoAnswer) {
		return body
	}
	return raw
}

func IsRefusal(raw string) bool {
	cleaned := strings.ToLower(withoutCodeFence(raw))
	cleaned = strings.TrimSpace(strings.TrimRight(cleaned, "."))
	return strings.HasPrefix(cleaned, NoAnswer) || strings.HasSuffix(cleaned, NoAnswer)
}

func Parse(raw string, sourceCount int) (string, map[int]bool) {
	if IsRefusal(raw) {
		return "", nil
	}
	cleaned := withoutCodeFence(raw)
	text, claimedSources := splitAnswer(cleaned, sourceCount)
	text = repeatedHeader.ReplaceAllString(text, "")

	// Inline markers are authoritative when present, even when every marker
	// was invalid and the legacy JSON envelope claims a source.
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
	if len(claimedSources) == 0 || utf8.RuneCountInString(text) < 120 && rejectedAnswer.MatchString(text) {
		return "", claimedSources
	}
	return text, claimedSources
}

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

func parseAnswerJSON(raw string) map[string]json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &object) == nil {
		return object
	}
	// Some older model responses embedded unescaped LaTeX in JSON strings.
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
