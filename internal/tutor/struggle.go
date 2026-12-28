package tutor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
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
