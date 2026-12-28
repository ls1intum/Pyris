package tutor

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

func (s *Service) Autonomous(ctx context.Context, dto api.AutonomousTutorPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, settings: dto.Settings, reporter: cb}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: r.role("autonomous_tutor_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the autonomous tutor pipeline."
	model, err := s.models.Resolve(req.Role)
	if err != nil {
		return r.failed(ctx, failureMessage, err)
	}
	material := r.discussionMaterial(ctx, dto.Course.Id)
	responses := api.Value(dto.Post.Answers)
	question := dto.Post.Content
	post := renderPrompt("autonomous_tutor_system_prompt", promptData{
		"allow_lecture_tool": material.allowLecture, "allow_faq_tool": material.allowFAQ,
		"is_programming_exercise": dto.ProgrammingExercise != nil, "is_text_exercise": dto.TextExercise != nil,
		"student_question": question, "has_discussion": len(responses) != 0,
		"discussion_responses": autonomousDiscussion(responses), "course_name": textOr(dto.Course.Name, "the course"),
	})
	req.Logprobs = model.SupportsLogprobs
	if req.Logprobs {
		if model.SupportsTopLogprobs {
			req.TopLogprobs = defaultTopLogprobs
		}
	} else if isLargeModel(model.ID) {
		post += "\n\n" + renderPrompt("autonomous_tutor_confidence_combo", nil)
	} else {
		post += "\n\n" + renderPrompt("autonomous_tutor_confidence_basic", nil)
	}
	req.Messages = promptHistory(post, "", nil, currentDateNote(), false)

	var tools []tool
	if exercise := dto.ProgrammingExercise; exercise != nil {
		tools = append(tools, problemStatementTool(exercise.ProblemStatement), exerciseDetailsTool(exercise.StartDate, exercise.EndDate))
	}
	if exercise := dto.TextExercise; exercise != nil {
		if dto.ProgrammingExercise == nil {
			tools = append(tools, problemStatementTool(exercise.ProblemStatement))
		}
		tools = append(tools, exampleSolutionTool(exercise))
	}
	tools = discussionTools(tools, material, dto.Course)
	generated, err := r.agent(ctx, agentOptions{request: req, model: model, tools: tools})
	if err != nil {
		return r.failed(ctx, failureMessage, err)
	}
	result := generated.final.Text
	if strings.Contains(result, "NO_RESPONSE_NEEDED") {
		return r.complete(callback.Fields{"result": nil, "confidence": 0.0}), nil
	}
	var confidence float64
	if req.Logprobs {
		confidence = logprobConfidence(generated.final.Logprobs)
	} else {
		result, confidence = parseConfidence(result)
	}
	return r.complete(callback.Fields{"result": result, "confidence": confidence}), nil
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
