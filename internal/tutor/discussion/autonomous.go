package discussion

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

func (s *Service) AnswerPost(ctx context.Context, dto api.AutonomousTutorPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := agent.Run{Clients: (*agent.Clients)(s), Settings: dto.Settings, Reporter: cb}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: r.Role("autonomous_tutor_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the autonomous tutor pipeline."
	model, err := s.Models.Resolve(req.Role)
	if err != nil {
		return r.Failed(ctx, failureMessage, err)
	}
	material := discussionMaterial(ctx, &r, dto.Course.Id)
	responses := api.Value(dto.Post.Answers)
	question := dto.Post.Content
	post := prompts.Render("autonomous_tutor_system_prompt", prompts.Data{
		"allow_lecture_tool": material.HasLectures, "allow_faq_tool": material.HasFAQs,
		"is_programming_exercise": dto.ProgrammingExercise != nil, "is_text_exercise": dto.TextExercise != nil,
		"student_question": question, "has_discussion": len(responses) != 0,
		"discussion_responses": autonomousDiscussion(responses), "course_name": api.TextOr(dto.Course.Name, "the course"),
	})
	req.Logprobs = model.SupportsLogprobs
	if req.Logprobs {
		if model.SupportsTopLogprobs {
			req.TopLogprobs = confidence.TopLogprobs
		}
	} else if confidence.IsLargeModel(model.ID) {
		post += "\n\n" + prompts.Render("autonomous_tutor_confidence_combo", nil)
	} else {
		post += "\n\n" + prompts.Render("autonomous_tutor_confidence_basic", nil)
	}
	req.Messages = conversation.ModelMessages(post, "", nil, currentDateNote(), false)

	var tools []agent.Tool
	if exercise := dto.ProgrammingExercise; exercise != nil {
		tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement), artemistools.ExerciseDates(exercise.StartDate, exercise.EndDate))
	}
	if exercise := dto.TextExercise; exercise != nil {
		if dto.ProgrammingExercise == nil {
			tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
		}
		tools = append(tools, artemistools.ExampleSolution(exercise))
	}
	tools = discussionTools(tools, material, dto.Course)
	generated, err := r.RunTools(ctx, agent.Options{Request: req, Model: model, Tools: tools})
	if err != nil {
		return r.Failed(ctx, failureMessage, err)
	}
	result := generated.Final.Text
	if strings.Contains(result, "NO_RESPONSE_NEEDED") {
		return r.Complete(callback.Fields{"result": nil, "confidence": 0.0}), nil
	}
	var certainty float64
	if req.Logprobs {
		certainty = confidence.FromLogprobs(generated.Final.Logprobs)
	} else {
		result, certainty = confidence.FromAnswer(result)
	}
	return r.Complete(callback.Fields{"result": result, "confidence": certainty}), nil
}

func autonomousDiscussion(answers []api.AnswerPostDTO) string {
	var lines []string
	for _, answer := range answers {
		if text := discussionAnswer(answer); text != "" {
			lines = append(lines, "- "+text)
		}
	}
	return strings.Join(lines, "\n")
}
