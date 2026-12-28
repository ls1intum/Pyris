package struggle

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

type Service agent.Clients

func (s *Service) Intervene(ctx context.Context, dto api.StruggleInterventionPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := agent.Run{Clients: (*agent.Clients)(s), Settings: dto.Settings, Reporter: cb}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: r.Role("struggle_intervention_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "Error in struggle-intervention pipeline."
	model, err := s.Models.Resolve(req.Role)
	if err != nil {
		return r.Failed(ctx, failureMessage, err)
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
	var episode prompts.Data
	var hints []prompts.Data
	if dto.Episode != nil {
		for _, hint := range api.Value(dto.Episode.Hints) {
			hints = append(hints, prompts.Data{"level": hint.Level, "at_session_s": hint.AtSessionS, "text": hint.Text})
		}
		episode = prompts.Data{"hints": hints}
	}
	rung := min(2, len(hints)+1)
	if intent == api.HelpRequest {
		rung = min(3, len(hints)+1)
	}
	prompt := prompts.Render(name, prompts.Data{
		"course_name": api.TextOr(api.Value(dto.Course).Name, "the course"), "signal_summary": summarizeSignal(dto.StruggleSignal),
		"episode": episode, "proactivity_mode": proactivity, "prior": len(hints), "rung": rung,
	})
	history := conversation.WithContent(conversation.Recent(conversation.WithoutSummaries(api.Value(dto.ChatHistory))))
	req.Messages = conversation.ModelMessages(prompt, "", history, "", false)

	var tools []agent.Tool
	if exercise := dto.ProgrammingExercise; exercise != nil {
		tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
	}
	var repository map[string]string
	if submission := dto.ProgrammingExerciseSubmission; submission != nil {
		repository = api.Value(submission.Repository)
		tools = append(tools, artemistools.SubmissionDetails(submission), artemistools.BuildLogs(submission), artemistools.Feedback(submission),
			artemistools.RepositoryFiles(repository), artemistools.FileLookup(repository, true), liveDiffTool(submission))
	}
	result, err := r.RunTools(ctx, agent.Options{Request: req, Model: model, Tools: tools})
	if err != nil {
		return r.Failed(ctx, failureMessage, err)
	}
	if intent == api.ConfirmClose {
		return r.Complete(parseConfirmClose(result.Final.Text)), nil
	}
	gate := parseStruggleGate(result.Final.Text, repository)
	if intent == api.HelpRequest && (gate.parseFailed || gate.action == "silent") {
		reason := "silent, which this intent forbids"
		if gate.parseFailed {
			reason = "unusable model output"
		}
		message := fmt.Sprintf("Struggle-intervention help request produced %s.", reason)
		return r.Complete(callback.Fields{"rationale": gate.rationale}), callback.Failure("", message, errors.New(reason))
	}
	return r.Complete(callback.Fields{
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
