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

func nonBlankJSON(raw json.RawMessage) *string {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil || strings.TrimSpace(text) == "" {
		return nil
	}
	return &text
}

type struggleGate struct {
	action      string
	message     *string
	confidence  float64
	rationale   *string
	file        *string
	line        *int
	inlineHint  *string
	parseFailed bool
}

func validGateAction(action string) bool {
	return action == "active" || action == "ambient" || action == "silent"
}

func parseStruggleGate(raw string, repository map[string]string) struggleGate {
	failed := func(rationale string) struggleGate {
		return struggleGate{action: "silent", rationale: nonempty(rationale), parseFailed: true}
	}
	if raw == "" {
		return failed("")
	}
	o := modeltext.OuterObject(raw)
	if o == nil {
		return failed("unparseable model output")
	}
	action := api.Value(nonBlankJSON(o["action"]))
	if !validGateAction(action) {
		return failed("invalid action")
	}
	gate := struggleGate{action: action, rationale: nonBlankJSON(o["rationale"]), confidence: parseGateConfidence(o["confidence"])}
	if action != "silent" {
		gate.message = nonBlankJSON(o["message"])
		if gate.message == nil {
			return failed("non-silent action without message")
		}
		if cue := cleanInlineHint(api.Value(nonBlankJSON(o["inlineHint"]))); cue != "" {
			if file, line := validStruggleAnchor(o["anchor"], repository); file != "" {
				gate.file, gate.line, gate.inlineHint = &file, &line, &cue
			}
		}
	}
	return gate
}

func nonempty(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func parseGateConfidence(raw json.RawMessage) float64 {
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
	return confidence.UnitInterval(number)
}

func cleanInlineHint(hint string) string {
	cue := strings.Join(strings.Fields(strings.ReplaceAll(hint, "`", "")), " ")
	head := pythontext.Prefix(cue, 60)
	if len(head) == len(cue) {
		return cue
	}
	if cut := strings.LastIndexByte(head, ' '); cut > 0 {
		return head[:cut] + "…"
	}
	return ""
}

func validStruggleAnchor(raw json.RawMessage, repository map[string]string) (string, int) {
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
