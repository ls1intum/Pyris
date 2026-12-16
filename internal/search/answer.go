package search

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const noAnswer = "!none!"

var (
	headerEcho      = regexp.MustCompile(`\s*[—-]\s*Course information\b`)
	trailingSources = regexp.MustCompile(`(?i)\s*used[_ ]?sources\s*:?\s*\[([^\]]*)\]\s*\.?\s*$`)
	rejectedAnswer  = regexp.MustCompile(`(?i)not (?:covered|mentioned|discussed|found|available|provided|present|included)|not (?:in|part of) the (?:course|lecture|material|content|slides)|no (?:mention|reference|explanation|definition|description|information)|does not (?:cover|mention|discuss|provide|include|contain|address)|can(?:not|['’]t) (?:answer|find|provide|address)`)
	claimMarkers    = regexp.MustCompile(`([.!?]|\$\$) ?((?:\[\d+\])+)`)
	singleMarker    = regexp.MustCompile(`\[(\d+)\]`)
	digits          = regexp.MustCompile(`\d+`)
)

func cleanAnswerOutput(raw string) string {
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
	if strings.HasPrefix(body, "{") || strings.HasPrefix(strings.ToLower(body), noAnswer) {
		return body
	}
	return raw
}

func deliberateRefusal(raw string) bool {
	cleaned := strings.ToLower(cleanAnswerOutput(raw))
	cleaned = strings.TrimSpace(strings.TrimRight(cleaned, "."))
	return strings.HasPrefix(cleaned, noAnswer) || strings.HasSuffix(cleaned, noAnswer)
}

func parseAnswer(raw string, count int) (string, map[int]bool) {
	if deliberateRefusal(raw) {
		return "", nil
	}
	cleaned := cleanAnswerOutput(raw)
	text, claimedSources := extractAnswer(cleaned, count)
	text = headerEcho.ReplaceAllString(text, "")

	// Inline markers are authoritative when present, even when every marker
	// was invalid and the legacy JSON envelope claims a source.
	if claimMarkers.MatchString(text) {
		claimedSources = make(map[int]bool)
		text = rewriteMarkers(text, func(ids []int) []int {
			kept := make([]int, 0, len(ids))
			last := 0
			for _, id := range ids {
				if id >= 1 && id <= count && id != last {
					kept = append(kept, id)
					claimedSources[id-1] = true
					last = id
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

func extractAnswer(cleaned string, count int) (string, map[int]bool) {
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
				if err == nil && id >= 1 && id <= count {
					used[id-1] = true
				}
			}
		}
		return text, used
	}
	if match := trailingSources.FindStringSubmatchIndex(cleaned); match != nil {
		for _, raw := range digits.FindAllString(cleaned[match[2]:match[3]], -1) {
			if id, err := strconv.Atoi(raw); err == nil && id >= 1 && id <= count {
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

func rewriteMarkers(text string, rewrite func([]int) []int) string {
	return claimMarkers.ReplaceAllStringFunc(text, func(match string) string {
		start := strings.IndexByte(match, '[')
		markers := match[start:]
		values := make([]int, 0, strings.Count(markers, "["))
		for _, marker := range singleMarker.FindAllStringSubmatch(markers, -1) {
			if id, err := strconv.Atoi(marker[1]); err == nil {
				values = append(values, id)
			}
		}
		var out strings.Builder
		out.WriteString(match[:start])
		for _, id := range rewrite(values) {
			out.WriteByte('[')
			out.WriteString(strconv.Itoa(id))
			out.WriteByte(']')
		}
		return out.String()
	})
}

func readingOrder(answer string, used map[int]bool) []int {
	order := make([]int, 0, len(used))
	seen := make(map[int]bool, len(used))
	for _, chain := range claimMarkers.FindAllString(answer, -1) {
		for _, marker := range singleMarker.FindAllStringSubmatch(chain, -1) {
			id, err := strconv.Atoi(marker[1])
			if err == nil && used[id-1] && !seen[id-1] {
				order = append(order, id-1)
				seen[id-1] = true
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(used)) {
		if !seen[id] {
			order = append(order, id)
		}
	}
	return order
}

func renumberMarkers(answer string, order []int) string {
	renumber := make(map[int]int, len(order))
	for i, old := range order {
		renumber[old+1] = i + 1
	}
	return rewriteMarkers(answer, func(ids []int) []int {
		next := ids[:0]
		for _, id := range ids {
			if newID, ok := renumber[id]; ok {
				next = append(next, newID)
			}
		}
		return next
	})
}
