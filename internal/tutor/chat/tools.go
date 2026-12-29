package chat

// This file chooses the tools for an answer.

import (
	"context"
	"fmt"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// chatTools returns the tools for this request. Searches, the position in a
// lecture and the files of a submission are offered only if there is something
// to find. The other tools tell the model when data is missing.
func (c *chatRun) chatTools(history []api.PyrisMessage) []agent.Tool {
	tools := make([]agent.Tool, 0, 16)
	if c.material.HasLectures {
		tools = append(tools, c.material.LectureSearch())
	}
	if lectures := api.Value(c.request.Course.Lectures); len(lectures) != 0 {
		tools = append(tools, artemistools.LectureList(lectures))
	}
	if c.material.HasLectures {
		if c.view.CombinedUnitID > 0 {
			tools = append(tools, c.view.PointOut(&c.material))
		}
		if len(c.view.Contents) != 0 {
			tools = append(tools, c.view.CurrentPosition())
		}
	}
	if c.material.HasFAQs {
		tools = append(tools, c.material.FAQSearch())
	}
	submission := c.request.ProgrammingExerciseSubmission
	exerciseID, _, _, _, start, end := c.exerciseDetails()
	tools = append(tools, artemistools.CourseDetails(c.request.Course, false), artemistools.ExerciseList(api.Value(c.request.Course.Exercises)),
		c.problemStatementTool(), c.onlyInOriginalContext(artemistools.SubmissionDetails(submission)))
	if exerciseID != 0 {
		tools = append(tools, c.onlyInOriginalContext(artemistools.ExerciseDates(start, end)))
	}
	tools = append(tools, c.onlyInOriginalContext(artemistools.BuildLogs(submission)), c.onlyInOriginalContext(artemistools.Feedback(submission)))
	if submission != nil {
		repository := api.Value(submission.Repository)
		tools = append(tools, c.onlyInOriginalContext(artemistools.RepositoryFiles(repository)), c.onlyInOriginalContext(artemistools.FileLookup(repository, false)))
	}
	if c.request.ProgrammingExercise == nil && c.request.TextExercise == nil {
		tools = append(tools, c.quizTool(history))
	}
	return append(tools, c.contextSwitchTool())
}

// onlyInOriginalContext returns a tool that refuses to work after a switch. The
// request contains only the submission for the original exercise, and the model
// must not show it as that of another one.
func (c *chatRun) onlyInOriginalContext(tool agent.Tool) agent.Tool {
	invoke := tool.Invoke
	tool.Invoke = func(ctx context.Context, arguments agent.Arguments) (any, error) {
		if c.switchTo != nil {
			_, title, _, _, _, _ := c.exerciseDetails()
			return fmt.Sprintf("Unavailable: this tool only has data of the exercise '%s', and you switched the chat context away from it in this response. "+
				"Do not present that data as data of the new context. The data of the new context is available from the student's next message on.", title), nil
		}
		return invoke(ctx, arguments)
	}
	return tool
}

// findExercise returns an exercise of the course.
func (c *chatRun) findExercise(id int) (api.ExerciseWithSubmissionsDTO, bool) {
	for _, exercise := range api.Value(c.request.Course.Exercises) {
		if exercise.Id == id {
			return exercise, true
		}
	}
	return api.ExerciseWithSubmissionsDTO{}, false
}

// exerciseChatMode returns the kind of chat for an exercise, or an empty string
// if there is none for its type.
func exerciseChatMode(exercise api.ExerciseWithSubmissionsDTO) api.IrisChatMode {
	switch artemistools.NormalizeExerciseType(exercise.Type) {
	case "PROGRAMMING":
		return api.PROGRAMMINGEXERCISECHAT
	case "TEXT":
		return api.TEXTEXERCISECHAT
	default:
		return ""
	}
}

// problemStatementTool returns the tool for the task of any exercise in the
// course. If it is not the active one, the result reminds the model to switch.
func (c *chatRun) problemStatementTool() agent.Tool {
	const name = "get_exercise_problem_statement"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{{Name: "exercise_id", Type: "integer"}},
		Invoke: func(_ context.Context, arguments agent.Arguments) (any, error) {
			if len(api.Value(c.request.Course.Exercises)) == 0 {
				return "No exercises available", nil
			}
			id := arguments.Integer("exercise_id")
			exercise, ok := c.findExercise(id)
			if !ok {
				return "Exercise not found", nil
			}
			text := api.TextOr(exercise.ProblemStatement, "No problem statement provided")
			activeID := c.originalEntityID()
			if c.switchTo != nil {
				activeID = &c.switchTo.EntityID
			}
			if mode := exerciseChatMode(exercise); mode != "" &&
				(mode != c.activeMode() || activeID == nil || *activeID != id) {
				text += fmt.Sprintf("\n\nNote: the exercise '%s' (ID %d) is not the active context of this chat. "+
					"If the student is asking about this exercise, call `switch_chat_context` with mode %q and entity_id %d before you answer. "+
					"Do not switch if the student only mentions it in passing or compares it with the active context.",
					exercise.Title, id, mode, id)
			}
			return text, nil
		},
	}
}
