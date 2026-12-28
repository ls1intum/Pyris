package discussion

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

type Service agent.Clients

func (s *Service) SuggestReply(ctx context.Context, dto api.CommunicationTutorSuggestionPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := agent.Run{Clients: (*agent.Clients)(s), Settings: dto.Settings, Reporter: cb}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: r.Role("tutor_suggestion_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the tutor suggestion pipeline."
	model, err := s.Models.Resolve(req.Role)
	if err != nil {
		return r.Failed(ctx, failureMessage, err)
	}

	visible := conversation.WithoutSummaries(api.Value(dto.ChatHistory))
	history := conversation.WithContent(conversation.Recent(visible))
	isProgramming := dto.ProgrammingExerciseDTO != nil
	isText := dto.TextExerciseDTO != nil
	material := discussionMaterial(ctx, &r, dto.Course.Id)
	prompt := prompts.Render("tutor_suggestion_chat_system_prompt", prompts.Data{
		"allow_lecture_tool": material.HasLectures, "allow_faq_tool": material.HasFAQs, "is_programming_exercise": isProgramming,
		"is_text_exercise": isText, "tutor_query": conversation.LatestUserText(history) != "", "discussion": tutorDiscussion(dto.Post),
		"course_name": api.TextOr(dto.Course.Name, "the course"), "regeneration_requested": len(history) > 0 && history[len(history)-1].Sender == api.ARTIFACT,
	})
	req.Messages = conversation.ModelMessages(prompt, "", history, currentDateNote(), false)
	var tools []agent.Tool
	if exercise := dto.ProgrammingExerciseDTO; exercise != nil {
		tools = append(tools, artemistools.ExerciseDates(exercise.StartDate, exercise.EndDate))
		if submission := dto.Submission; submission != nil {
			repository := api.Value(submission.Repository)
			tools = append(tools, artemistools.SubmissionDetails(submission), artemistools.BuildLogs(submission), artemistools.Feedback(submission),
				artemistools.RepositoryFiles(repository), artemistools.FileLookup(repository, false), artemistools.ProblemStatement(exercise.ProblemStatement))
		} else {
			// The problem statement is available even before the student submits.
			tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
		}
	}
	if exercise := dto.TextExerciseDTO; exercise != nil {
		if !isProgramming {
			tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
		}
		tools = append(tools, artemistools.ExampleSolution(exercise))
	}
	if len(visible) > 0 {
		tools = append(tools, artemistools.LastSuggestion(visible))
	}
	tools = discussionTools(tools, material, dto.Course)
	result, err := r.RunTools(ctx, agent.Options{Request: req, Model: model, Tools: tools})
	if err != nil {
		return r.Failed(ctx, failureMessage, err)
	}
	return r.Complete(tutorSuggestionFields(result.Final.Text)), nil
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

func tutorSuggestionFields(text string) callback.Fields {
	const unavailable = "No suggestions generated, please try again."
	var response struct {
		Reply       any
		Suggestions json.RawMessage
	}
	result := callback.Fields{"result": nil, "artifact": unavailable}
	if err := json.Unmarshal([]byte(modeltext.UnwrapJSON(text)), &response); err != nil {
		if strings.TrimSpace(text) != "" {
			result["artifact"] = text
		}
		return result
	}
	if reply, _ := response.Reply.(string); strings.TrimSpace(reply) != "" {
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
