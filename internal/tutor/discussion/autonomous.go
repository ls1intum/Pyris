package discussion

// This file answers a question on its own.

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/confidence"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// AnswerPost returns an answer in the field result and how certain it is in
// confidence. The result is null if the model finds that no answer is needed.
//
// The confidence is calculated from the probabilities of the words if the
// provider returns them. Otherwise the prompt asks the model for it, see
// package confidence.
func (s *Service) AnswerPost(ctx context.Context, request api.AutonomousTutorPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	run := agent.Run{Clients: (*agent.Clients)(s), Settings: request.Settings, Reporter: reporter}
	reporter.Update(nil)
	modelRequest := llm.ChatRequest{
		Role: run.Role("autonomous_tutor_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the autonomous tutor pipeline."
	model, err := s.Models.Resolve(modelRequest.Role)
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}
	searchTools := searchToolsFor(ctx, &run, request.Course.Id)
	answers := api.Value(request.Post.Answers)
	question := request.Post.Content
	systemPrompt := prompts.Render("autonomous_tutor_system_prompt", prompts.Data{
		"allow_lecture_tool": searchTools.HasLectures, "allow_faq_tool": searchTools.HasFAQs,
		"is_programming_exercise": request.ProgrammingExercise != nil, "is_text_exercise": request.TextExercise != nil,
		"student_question": question, "has_discussion": len(answers) != 0,
		"discussion_responses": listAnswers(answers), "course_name": api.TextOr(request.Course.Name, "the course"),
	})
	modelRequest.Logprobs = model.SupportsLogprobs
	if modelRequest.Logprobs {
		if model.SupportsTopLogprobs {
			modelRequest.TopLogprobs = confidence.TopLogprobs
		}
	} else if confidence.IsLargeModel(model.ID) {
		systemPrompt += "\n\n" + prompts.Render("autonomous_tutor_confidence_combo", nil)
	} else {
		systemPrompt += "\n\n" + prompts.Render("autonomous_tutor_confidence_basic", nil)
	}
	modelRequest.Messages = conversation.ModelMessages(systemPrompt, "", nil, currentDateNote(), false)

	var tools []agent.Tool
	if exercise := request.ProgrammingExercise; exercise != nil {
		tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement), artemistools.ExerciseDates(exercise.StartDate, exercise.EndDate))
	}
	if exercise := request.TextExercise; exercise != nil {
		if request.ProgrammingExercise == nil {
			tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
		}
		tools = append(tools, artemistools.ExampleSolution(exercise))
	}
	tools = withCommonTools(tools, searchTools, request.Course)
	generated, err := run.RunTools(ctx, agent.Options{Request: modelRequest, Model: model, Tools: tools})
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}
	result := generated.Final.Text
	if strings.Contains(result, "NO_RESPONSE_NEEDED") {
		return run.WithUsage(callback.Fields{"result": nil, "confidence": 0.0}), nil
	}
	var certainty float64
	if modelRequest.Logprobs {
		certainty = confidence.FromLogprobs(generated.Final.Logprobs)
	} else {
		result, certainty = confidence.FromAnswer(result)
	}
	return run.WithUsage(callback.Fields{"result": result, "confidence": certainty}), nil
}

// listAnswers returns the answers to the post for the prompt, one per line.
func listAnswers(answers []api.AnswerPostDTO) string {
	var lines []string
	for _, answer := range answers {
		if text := visibleAnswerText(answer); text != "" {
			lines = append(lines, "- "+text)
		}
	}
	return strings.Join(lines, "\n")
}
