package struggle

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/confidence"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

func nonBlankText(raw json.RawMessage) *string {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil || strings.TrimSpace(text) == "" {
		return nil
	}
	return &text
}

type decision struct {
	action      string
	message     *string
	confidence  float64
	rationale   *string
	file        *string
	line        *int
	inlineHint  *string
	parseFailed bool
}

func isValidAction(action string) bool {
	return action == "active" || action == "ambient" || action == "silent"
}

func parseDecision(text string, repository map[string]string) decision {
	failed := func(rationale string) decision {
		return decision{action: "silent", rationale: nilIfEmpty(rationale), parseFailed: true}
	}
	if text == "" {
		return failed("")
	}
	answer := modeltext.OuterObject(text)
	if answer == nil {
		return failed("unparseable model output")
	}
	action := api.Value(nonBlankText(answer["action"]))
	if !isValidAction(action) {
		return failed("invalid action")
	}
	result := decision{action: action, rationale: nonBlankText(answer["rationale"]), confidence: parseConfidence(answer["confidence"])}
	if action != "silent" {
		result.message = nonBlankText(answer["message"])
		if result.message == nil {
			return failed("non-silent action without message")
		}
		if hint := shortenHint(api.Value(nonBlankText(answer["inlineHint"]))); hint != "" {
			if file, line := parseAnchor(answer["anchor"], repository); file != "" {
				result.file, result.line, result.inlineHint = &file, &line, &hint
			}
		}
	}
	return result
}

func nilIfEmpty(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func parseConfidence(raw json.RawMessage) float64 {
	var number float64
	if err := json.Unmarshal(raw, &number); err != nil {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0
		}
		number, _ = strconv.ParseFloat(strings.TrimSpace(text), 64)
	}
	if math.IsInf(number, 0) || math.IsNaN(number) {
		return 0
	}
	return confidence.ClampProbability(number)
}

func shortenHint(hint string) string {
	text := strings.Join(strings.Fields(strings.ReplaceAll(hint, "`", "")), " ")
	shortened := pythontext.Prefix(text, 60)
	if len(shortened) == len(text) {
		return text
	}
	if cut := strings.LastIndexByte(shortened, ' '); cut > 0 {
		return shortened[:cut] + "…"
	}
	return ""
}

func parseAnchor(raw json.RawMessage, repository map[string]string) (string, int) {
	var anchor struct {
		File string
		Line int
	}
	if err := json.Unmarshal(raw, &anchor); err != nil || anchor.Line < 1 {
		return "", 0
	}
	path := strings.TrimSpace(anchor.File)
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", 0
		}
	}
	if content, ok := repository[path]; ok && anchor.Line <= len(pythontext.SplitLines(content)) {
		return path, anchor.Line
	}
	return "", 0
}
