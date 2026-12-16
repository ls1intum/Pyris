package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/pmezard/go-difflib/difflib"
)

func (s *Service) Struggle(ctx context.Context, dto api.StruggleInterventionPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, settings: dto.Settings, reporter: cb}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: r.role("struggle_intervention_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "Error in struggle-intervention pipeline."
	model, err := s.models.Resolve(req.Role)
	if err != nil {
		return r.failed(ctx, failureMessage, err)
	}
	intent := api.Value(dto.Intent)
	name := "struggle_intervention_system_prompt"
	switch intent {
	case api.ConfirmClose:
		name = "struggle_confirm_close_system_prompt"
	case api.HelpRequest:
		name = "struggle_help_request_system_prompt"
	}
	proactivity := api.Value(dto.ProactivityMode)
	if proactivity == "" {
		proactivity = api.Push
	}
	var episode promptData
	var hints []promptData
	if dto.Episode != nil {
		for _, hint := range api.Value(dto.Episode.Hints) {
			hints = append(hints, promptData{"level": hint.Level, "at_session_s": hint.AtSessionS, "text": hint.Text})
		}
		episode = promptData{"hints": hints}
	}
	rung := min(2, len(hints)+1)
	if intent == api.HelpRequest {
		rung = min(3, len(hints)+1)
	}
	prompt := renderPrompt(name, promptData{
		"course_name": textOr(api.Value(dto.Course).Name, "the course"), "signal_summary": summarizeSignal(dto.StruggleSignal),
		"episode": episode, "proactivity_mode": proactivity, "prior": len(hints), "rung": rung,
	})
	history := filterHistory(recentHistory(historyWithoutSummaries(api.Value(dto.ChatHistory))))
	req.Messages = promptHistory(prompt, "", history, "", false)

	var tools []tool
	if exercise := dto.ProgrammingExercise; exercise != nil {
		tools = append(tools, problemStatementTool(exercise.ProblemStatement))
	}
	var repository map[string]string
	if submission := dto.ProgrammingExerciseSubmission; submission != nil {
		repository = api.Value(submission.Repository)
		tools = append(tools, submissionDetailsTool(submission), buildLogsTool(submission), feedbackTool(submission),
			repositoryTool(repository), fileLookupTool(repository, true), liveDiffTool(submission))
	}
	result, err := r.agent(ctx, agentOptions{request: req, model: model, tools: tools})
	if err != nil {
		return r.failed(ctx, failureMessage, err)
	}
	if intent == api.ConfirmClose {
		return r.complete(parseConfirmClose(result.final.Text)), nil
	}
	gate := parseStruggleGate(result.final.Text, repository)
	if intent == api.HelpRequest && (gate.parseFailed || gate.action == "silent") {
		reason := "silent, which this intent forbids"
		if gate.parseFailed {
			reason = "unusable model output"
		}
		message := fmt.Sprintf("Struggle-intervention help request produced %s.", reason)
		return r.complete(callback.Fields{"rationale": gate.rationale}), callback.Failure("", message, errors.New(reason))
	}
	return r.complete(callback.Fields{
		"action": gate.action, "result": gate.message, "confidence": gate.confidence, "rationale": gate.rationale,
		"anchor_file": gate.file, "anchor_line": gate.line, "inline_hint": gate.inlineHint,
	}), nil
}

func summarizeSignal(signal api.StruggleSignal) string {
	alert := signal.Alert
	trajectory := signal.Trajectory[max(0, len(signal.Trajectory)-6):]
	ticks := make([]string, len(trajectory))
	for i, tick := range trajectory {
		ticks[i] = fmt.Sprintf("(t=%.0f,sBase=%.2f)", tick.T, tick.S)
	}
	display := strings.Join(ticks, " ")
	if display == "" {
		display = "none"
	}
	boundary := string(alert.PrimaryBoundary)
	if boundary == "TPS" {
		boundary = "TPS (test stagnation: several consecutive builds without passing any new test - stalled, regressed, or failing outright)"
	}
	return fmt.Sprintf("primary boundary: %s; severity sBase=%.2f; path=%s; recent sBase trajectory: %s; session %.0fs.",
		boundary, alert.Severity, alert.Path, display, signal.SessionSeconds)
}

func extractJSONObject(raw string) map[string]json.RawMessage {
	left, right := strings.IndexByte(raw, '{'), strings.LastIndexByte(raw, '}')
	if left < 0 || right <= left {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw[left:right+1]), &fields); err != nil {
		return nil
	}
	return fields
}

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
	o := extractJSONObject(raw)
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
	return unitInterval(number)
}

func cleanInlineHint(hint string) string {
	cue := strings.Join(strings.Fields(strings.ReplaceAll(hint, "`", "")), " ")
	head := clipRunes(cue, 60)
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
	if content, ok := repository[path]; ok && anchor.Line <= len(splitLines(content)) {
		return path, anchor.Line
	}
	return "", 0
}

func parseConfirmClose(raw string) callback.Fields {
	obj := extractJSONObject(raw)
	rationale := nonBlankJSON(obj["rationale"])
	fields := callback.Fields{"resolved": false, "closing_sentence": nil, "episode_label": nil, "rationale": rationale}
	if validGateAction(api.Value(nonBlankJSON(obj["action"]))) {
		fields["rationale"] = markRationale("refused close: answer carried a gate action", rationale)
		return fields
	}
	var resolved bool
	if err := json.Unmarshal(obj["resolved"], &resolved); err != nil || !resolved {
		return fields
	}
	fields["resolved"] = true
	sentence := nonBlankJSON(obj["closingSentence"])
	label := nonBlankJSON(obj["episodeLabel"])
	if sentence == nil || label == nil {
		fields["rationale"] = markRationale("degraded close: model omitted closingSentence/episodeLabel", rationale)
	}
	if sentence == nil {
		sentence = api.Ptr("Nice work, that looks resolved.")
	}
	if label == nil {
		label = api.Ptr("Resolved")
	}
	fields["closing_sentence"], fields["episode_label"] = sentence, label
	return fields
}

func markRationale(marker string, rationale *string) *string {
	if rationale != nil {
		marker += " (" + *rationale + ")"
	}
	return &marker
}

func liveDiffTool(submission *api.ProgrammingSubmissionDTO) tool {
	const name = "local_vs_submitted_diff"
	return noArgTool(name, describeTool(name), func() any {
		return localVsSubmittedDiff(submission)
	})
}

func localVsSubmittedDiff(submission *api.ProgrammingSubmissionDTO) string {
	const noChanges = "No code changes since the last submission (current working copy == submitted code)."
	const unavailable = "The last submitted code could not be read, so a diff of the working copy against it is unavailable (do not assume the live code equals the submitted code)."
	if submission == nil || !api.Value(submission.SubmittedRepositoryAvailable) {
		return unavailable
	}
	local := api.Value(submission.Repository)
	submitted := api.Value(submission.SubmittedRepository)
	var parts []string
	for _, path := range slices.Sorted(maps.Keys(submitted)) {
		if before, after := submitted[path], local[path]; before != after {
			text, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
				A: diffLines(before), B: diffLines(after), FromFile: "submitted/" + path, ToFile: "local/" + path, Context: 3,
			})
			if text != "" {
				parts = append(parts, text)
			}
		}
	}
	if len(parts) == 0 {
		return noChanges
	}
	return strings.Join(parts, "\n\n")
}

func diffLines(text string) []string {
	lines := splitLines(text)
	// Preserve the distinction between "code" and "code\n". The marker is
	// inserted in the un-terminated input block, so the difflib writer can
	// never run the following addition into the previous deletion.
	for i, line := range lines {
		if !strings.HasSuffix(line, "\n") && !strings.HasSuffix(line, "\r") {
			lines[i] = line + "\n\\ No newline at end of file\n"
		}
	}
	return lines
}
