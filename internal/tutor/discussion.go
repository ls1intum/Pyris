package tutor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

const hiddenAnswer = "[message hidden - user opted out of AI]"

func (s *Service) Suggest(ctx context.Context, dto api.CommunicationTutorSuggestionPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, settings: dto.Settings, reporter: cb}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: r.role("tutor_suggestion_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the tutor suggestion pipeline."
	model, err := s.models.Resolve(req.Role)
	if err != nil {
		return r.failed(ctx, failureMessage, err)
	}

	visible := historyWithoutSummaries(api.Value(dto.ChatHistory))
	history := filterHistory(recentHistory(visible))
	isProgramming := dto.ProgrammingExerciseDTO != nil
	isText := dto.TextExerciseDTO != nil
	material := r.discussionMaterial(ctx, dto.Course.Id)
	prompt := renderPrompt("tutor_suggestion_chat_system_prompt", promptData{
		"allow_lecture_tool": material.allowLecture, "allow_faq_tool": material.allowFAQ, "is_programming_exercise": isProgramming,
		"is_text_exercise": isText, "tutor_query": latestUserText(history) != "", "discussion": tutorDiscussion(dto.Post),
		"course_name": textOr(dto.Course.Name, "the course"), "regeneration_requested": len(history) > 0 && history[len(history)-1].Sender == api.ARTIFACT,
	})
	req.Messages = promptHistory(prompt, "", history, currentDateNote(), false)
	var tools []tool
	if exercise := dto.ProgrammingExerciseDTO; exercise != nil {
		tools = append(tools, exerciseDetailsTool(exercise.StartDate, exercise.EndDate))
		if submission := dto.Submission; submission != nil {
			repository := api.Value(submission.Repository)
			tools = append(tools, submissionDetailsTool(submission), buildLogsTool(submission), feedbackTool(submission),
				repositoryTool(repository), fileLookupTool(repository, false), problemStatementTool(exercise.ProblemStatement))
		} else {
			// The problem statement is available even before the student submits.
			tools = append(tools, problemStatementTool(exercise.ProblemStatement))
		}
	}
	if exercise := dto.TextExerciseDTO; exercise != nil {
		if !isProgramming {
			tools = append(tools, problemStatementTool(exercise.ProblemStatement))
		}
		tools = append(tools, exampleSolutionTool(exercise))
	}
	if len(visible) > 0 {
		tools = append(tools, lastArtifactTool(visible))
	}
	tools = discussionTools(tools, material, dto.Course)
	result, err := r.agent(ctx, agentOptions{request: req, model: model, tools: tools})
	if err != nil {
		return r.failed(ctx, failureMessage, err)
	}
	return r.complete(tutorSuggestionFields(result.final.Text)), nil
}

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

func (r *run) discussionMaterial(ctx context.Context, courseID int) materialTools {
	scope := r.scope(courseID)
	lectures, faqs := r.materialAvailability(ctx, scope)
	return materialTools{run: r, scope: func() search.Scope { return scope }, allowLecture: lectures, allowFAQ: faqs}
}

func discussionTools(tools []tool, material materialTools, course api.CourseDTO) []tool {
	if material.allowLecture {
		tools = append(tools, material.lectureTool())
	}
	if material.allowFAQ {
		tools = append(tools, material.faqTool())
	}
	return append(tools, courseDetailsTool(course, true))
}

func currentDateNote() string {
	return "Current Date: " + time.Now().UTC().Format("2006-01-02 15:04:05")
}

func tutorDiscussion(post api.PostDTO) string {
	if post.Content == "" {
		return "No post content available."
	}
	var out strings.Builder
	fmt.Fprintf(&out, "The post's question is: %s by user %d\n", post.Content, post.UserID)
	answers := api.Value(post.Answers)
	if len(answers) == 0 {
		return out.String() + "No previous responses yet."
	}
	out.WriteString("Previous responses:\n")
	for _, answer := range answers {
		if text := discussionAnswer(answer); text != "" {
			fmt.Fprintf(&out, "- %s by user %d\n", text, answer.UserID)
		}
	}
	return out.String()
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

func discussionAnswer(answer api.AnswerPostDTO) string {
	if api.Value(answer.Redacted) {
		return hiddenAnswer
	}
	return api.Value(answer.Content)
}

func tutorSuggestionFields(text string) callback.Fields {
	const unavailable = "No suggestions generated, please try again."
	var response struct {
		Reply       *string
		Suggestions json.RawMessage
	}
	result := callback.Fields{"result": nil, "artifact": unavailable}
	if err := json.Unmarshal([]byte(unwrapFence(text, "json")), &response); err != nil {
		if strings.TrimSpace(text) != "" {
			result["artifact"] = text
		}
		return result
	}
	if reply := api.Value(response.Reply); strings.TrimSpace(reply) != "" {
		result["result"] = reply
		// The pipeline prompt explicitly allows a reply without a new
		// suggestion. Artemis displays any artifact as a new suggestion.
		result["artifact"] = nil
	}
	if len(response.Suggestions) != 0 && string(response.Suggestions) != "null" {
		var suggestions string
		switch {
		case json.Unmarshal(response.Suggestions, &suggestions) != nil:
			result["artifact"] = string(response.Suggestions)
		case strings.TrimSpace(suggestions) != "":
			result["artifact"] = suggestions
		}
	}
	return result
}
