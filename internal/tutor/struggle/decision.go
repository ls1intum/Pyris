package struggle

// This file reads the decision about a hint.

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

// nonBlankText returns a JSON string, or nil if it is something else or empty.
func nonBlankText(raw json.RawMessage) *string {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil || strings.TrimSpace(text) == "" {
		return nil
	}
	return &text
}

// decision is the checked answer of the model.
type decision struct {
	// action is "active" for a hint that reaches out to the student, "ambient"
	// for one that waits to be seen, or "silent".
	action string
	// message is the hint. It is nil if action is "silent".
	message *string
	// confidence is from 0 to 1. Artemis can require a minimum.
	confidence float64
	// rationale is the reason for a log. The student does not see it.
	rationale *string
	// file, line and inlineHint mark a line in the editor. They are either all
	// set or all nil.
	file *string
	// line starts at 1.
	line       *int
	inlineHint *string
	// parseFailed is true if the answer could not be used. The action is
	// "silent" then, although the model has not chosen it.
	parseFailed bool
}

// isValidAction reports whether action is one of the three values.
func isValidAction(action string) bool {
	return action == "active" || action == "ambient" || action == "silent"
}

// parseDecision reads the answer in text. repository contains the files that
// the model could see. Everything that is not clear results in "silent".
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

// nilIfEmpty returns nil for an empty string.
func nilIfEmpty(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// parseConfidence accepts a number or a number in a string. Everything else is
// 0. A boolean in particular must not become 1.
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

// shortenHint prepares a hint for the editor, which shows it as plain text
// behind the line. It removes backticks and line breaks and cuts the hint after
// a word, so that it has at most 60 characters. It returns an empty string if
// this is not possible.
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

// parseAnchor returns the file and the line to mark, or an empty string and 0.
// The path must be relative, and the line must exist in a file that the model
// could see.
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
