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

func (s *Service) SuggestReply(ctx context.Context, request api.CommunicationTutorSuggestionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	run := agent.Run{Clients: (*agent.Clients)(s), Settings: request.Settings, Reporter: reporter}
	reporter.Update(nil)
	modelRequest := llm.ChatRequest{
		Role: run.Role("tutor_suggestion_pipeline", "chat"), PipelineID: "NOT_SET", Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the tutor suggestion pipeline."
	model, err := s.Models.Resolve(modelRequest.Role)
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}

	visible := conversation.WithoutSummaries(api.Value(request.ChatHistory))
	history := conversation.WithContent(conversation.Recent(visible))
	isProgramming := request.ProgrammingExerciseDTO != nil
	isText := request.TextExerciseDTO != nil
	searchTools := searchToolsFor(ctx, &run, request.Course.Id)
	prompt := prompts.Render("tutor_suggestion_chat_system_prompt", prompts.Data{
		"allow_lecture_tool": searchTools.HasLectures, "allow_faq_tool": searchTools.HasFAQs, "is_programming_exercise": isProgramming,
		"is_text_exercise": isText, "tutor_query": conversation.LatestUserText(history) != "", "discussion": describeThread(request.Post),
		"course_name": api.TextOr(request.Course.Name, "the course"), "regeneration_requested": len(history) > 0 && history[len(history)-1].Sender == api.ARTIFACT,
	})
	modelRequest.Messages = conversation.ModelMessages(prompt, "", history, currentDateNote(), false)
	var tools []agent.Tool
	if exercise := request.ProgrammingExerciseDTO; exercise != nil {
		tools = append(tools, artemistools.ExerciseDates(exercise.StartDate, exercise.EndDate))
		if submission := request.Submission; submission != nil {
			repository := api.Value(submission.Repository)
			tools = append(tools, artemistools.SubmissionDetails(submission), artemistools.BuildLogs(submission), artemistools.Feedback(submission),
				artemistools.RepositoryFiles(repository), artemistools.FileLookup(repository, false), artemistools.ProblemStatement(exercise.ProblemStatement))
		} else {
			// The problem statement is available even before the student submits.
			tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
		}
	}
	if exercise := request.TextExerciseDTO; exercise != nil {
		if !isProgramming {
			tools = append(tools, artemistools.ProblemStatement(exercise.ProblemStatement))
		}
		tools = append(tools, artemistools.ExampleSolution(exercise))
	}
	if len(visible) > 0 {
		tools = append(tools, artemistools.LastSuggestion(visible))
	}
	tools = withCommonTools(tools, searchTools, request.Course)
	result, err := run.RunTools(ctx, agent.Options{Request: modelRequest, Model: model, Tools: tools})
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}
	return run.WithUsage(suggestionFields(result.Final.Text)), nil
}

func describeThread(post api.PostDTO) string {
	if post.Content == "" {
		return "No post content available."
	}
	var text strings.Builder
	fmt.Fprintf(&text, "The post's question is: %s by user %d\n", post.Content, post.UserID)
	answers := api.Value(post.Answers)
	if len(answers) == 0 {
		return text.String() + "No previous responses yet."
	}
	text.WriteString("Previous responses:\n")
	for _, answer := range answers {
		if answerText := visibleAnswerText(answer); answerText != "" {
			fmt.Fprintf(&text, "- %s by user %d\n", answerText, answer.UserID)
		}
	}
	return text.String()
}

func suggestionFields(text string) callback.Fields {
	const unavailable = "No suggestions generated, please try again."
	var response struct {
		Reply       any
		Suggestions json.RawMessage
	}
	fields := callback.Fields{"result": nil, "artifact": unavailable}
	if err := json.Unmarshal([]byte(modeltext.UnwrapJSON(text)), &response); err != nil {
		if strings.TrimSpace(text) != "" {
			fields["artifact"] = text
		}
		return fields
	}
	if reply, _ := response.Reply.(string); strings.TrimSpace(reply) != "" {
		fields["result"] = reply
		// The pipeline prompt explicitly allows a reply without a new
		// suggestion. Artemis displays any artifact as a new suggestion.
		fields["artifact"] = nil
	}
	if len(response.Suggestions) != 0 && string(response.Suggestions) != "null" {
		var suggestions string
		switch {
		case json.Unmarshal(response.Suggestions, &suggestions) != nil:
			fields["artifact"] = string(response.Suggestions)
		case strings.TrimSpace(suggestions) != "":
			fields["artifact"] = suggestions
		}
	}
	return fields
}
