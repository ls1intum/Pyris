package struggle

// This file runs the pipeline.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// Service contains the pipeline. It is [agent.Clients] under another name, so
// that a method can be added to it.
type Service agent.Clients

// Intervene returns the decision of the model as the fields of the last
// callback. If the student has asked for help and there is no hint, it returns
// an error, because Artemis would otherwise show nothing.
func (s *Service) Intervene(ctx context.Context, request api.StruggleInterventionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	run := agent.Run{Clients: (*agent.Clients)(s), Settings: request.Settings, Reporter: reporter}
	reporter.Update(nil)
	modelRequest := llm.ChatRequest{
		Role: run.Role("struggle_intervention_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "Error in struggle-intervention pipeline."
	model, err := s.Models.Resolve(modelRequest.Role)
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}
	intent := api.Value(request.Intent)
	template := "struggle_intervention_system_prompt"
	switch intent {
	case api.ConfirmClose:
		template = "struggle_confirm_close_system_prompt"
	case api.HelpRequest:
		template = "struggle_help_request_system_prompt"
	}
	proactivity := api.Value(request.ProactivityMode)
	if proactivity == "" {
		proactivity = api.Push
	}
	var episode prompts.Data
	var hints []prompts.Data
	if request.Episode != nil {
		for _, hint := range api.Value(request.Episode.Hints) {
			hints = append(hints, prompts.Data{"level": hint.Level, "at_session_s": hint.AtSessionS, "text": hint.Text})
		}
		episode = prompts.Data{"hints": hints}
	}
	// Every hint may say more than the one before. The third level is only for
	// students who have asked. Artemis sends the hints that were already given.
	hintLevel := min(2, len(hints)+1)
	if intent == api.HelpRequest {
		hintLevel = min(3, len(hints)+1)
	}
	prompt := prompts.Render(template, prompts.Data{
		"course_name": api.TextOr(api.Value(request.Course).Name, "the course"), "signal_summary": summarizeSignal(request.StruggleSignal),
		"episode": episode, "proactivity_mode": proactivity, "prior": len(hints), "rung": hintLevel,
	})
	history := conversation.WithContent(conversation.Recent(conversation.WithoutSummaries(api.Value(request.ChatHistory))))
	modelRequest.Messages = conversation.ModelMessages(prompt, "", history, "", false)

	var tools []agent.Tool
	if exercise := request.ProgrammingExercise; exercise != nil {
		tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
	}
	var repository map[string]string
	if submission := request.ProgrammingExerciseSubmission; submission != nil {
		repository = api.Value(submission.Repository)
		tools = append(tools, artemistools.SubmissionDetails(submission), artemistools.BuildLogs(submission), artemistools.Feedback(submission),
			artemistools.RepositoryFiles(repository), artemistools.FileLookup(repository, true), liveDiffTool(submission))
	}
	result, err := run.RunTools(ctx, agent.Options{Request: modelRequest, Model: model, Tools: tools})
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}
	if intent == api.ConfirmClose {
		return run.WithUsage(closeFields(result.Final.Text)), nil
	}
	decided := parseDecision(result.Final.Text, repository)
	if intent == api.HelpRequest && (decided.parseFailed || decided.action == "silent") {
		reason := "silent, which this intent forbids"
		if decided.parseFailed {
			reason = "unusable model output"
		}
		message := fmt.Sprintf("Struggle-intervention help request produced %s.", reason)
		return run.WithUsage(callback.Fields{"rationale": decided.rationale}), callback.Failure("", message, errors.New(reason))
	}
	return run.WithUsage(callback.Fields{
		"action": decided.action, "result": decided.message, "confidence": decided.confidence, "rationale": decided.rationale,
		"anchor_file": decided.file, "anchor_line": decided.line, "inline_hint": decided.inlineHint,
	}), nil
}

// summarizeSignal describes the signal for the prompt. Only the last six
// measurements are included. The name TPS is explained, because a model cannot
// know it.
func summarizeSignal(signal api.StruggleSignal) string {
	alert := signal.Alert
	trajectory := signal.Trajectory[max(0, len(signal.Trajectory)-6):]
	ticks := make([]string, len(trajectory))
	for i, tick := range trajectory {
		ticks[i] = fmt.Sprintf("(t=%.0f,sBase=%.2f)", tick.T, tick.S)
	}
	recent := strings.Join(ticks, " ")
	if recent == "" {
		recent = "none"
	}
	boundary := string(alert.PrimaryBoundary)
	if boundary == "TPS" {
		boundary = "TPS (test stagnation: several consecutive builds without passing any new test - stalled, regressed, or failing outright)"
	}
	return fmt.Sprintf("primary boundary: %s; severity sBase=%.2f; path=%s; recent sBase trajectory: %s; session %.0fs.",
		boundary, alert.Severity, alert.Path, recent, signal.SessionSeconds)
}
