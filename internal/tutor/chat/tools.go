package chat

import (
	"context"
	"fmt"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

func (c *chatRun) chatTools(history []api.PyrisMessage) []agent.Tool {
	tools := make([]agent.Tool, 0, 16)
	if c.material.HasLectures {
		tools = append(tools, c.material.LectureSearch())
	}
	if lectures := api.Value(c.dto.Course.Lectures); len(lectures) != 0 {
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
	submission := c.dto.ProgrammingExerciseSubmission
	id, _, _, _, start, end := c.exerciseDetails()
	tools = append(tools, artemistools.CourseDetails(c.dto.Course, false), artemistools.ExerciseList(api.Value(c.dto.Course.Exercises)),
		c.otherExerciseStatement(), c.originalExerciseTool(artemistools.SubmissionDetails(submission)))
	if id != 0 {
		tools = append(tools, c.originalExerciseTool(artemistools.ExerciseDates(start, end)))
	}
	tools = append(tools, c.originalExerciseTool(artemistools.BuildLogs(submission)), c.originalExerciseTool(artemistools.Feedback(submission)))
	if submission != nil {
		repository := api.Value(submission.Repository)
		tools = append(tools, c.originalExerciseTool(artemistools.RepositoryFiles(repository)), c.originalExerciseTool(artemistools.FileLookup(repository, false)))
	}
	if c.dto.ProgrammingExercise == nil && c.dto.TextExercise == nil {
		tools = append(tools, c.quizTool(history))
	}
	return append(tools, c.contextSwitchTool())
}

func (c *chatRun) originalExerciseTool(t agent.Tool) agent.Tool {
	invoke := t.Invoke
	t.Invoke = func(ctx context.Context, args agent.Arguments) (any, error) {
		if c.switchTo != nil {
			_, title, _, _, _, _ := c.exerciseDetails()
			return fmt.Sprintf("Unavailable: this tool only has data of the exercise '%s', and you switched the chat context away from it in this response. "+
				"Do not present that data as data of the new context. The data of the new context is available from the student's next message on.", title), nil
		}
		return invoke(ctx, args)
	}
	return t
}

func (c *chatRun) exercise(id int) (api.ExerciseWithSubmissionsDTO, bool) {
	for _, exercise := range api.Value(c.dto.Course.Exercises) {
		if exercise.Id == id {
			return exercise, true
		}
	}
	return api.ExerciseWithSubmissionsDTO{}, false
}

func exerciseChatMode(exercise api.ExerciseWithSubmissionsDTO) api.IrisChatMode {
	switch artemistools.ExerciseType(exercise.Type) {
	case "PROGRAMMING":
		return api.PROGRAMMINGEXERCISECHAT
	case "TEXT":
		return api.TEXTEXERCISECHAT
	default:
		return ""
	}
}

func (c *chatRun) otherExerciseStatement() agent.Tool {
	const name = "get_exercise_problem_statement"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{{Name: "exercise_id", Kind: "integer"}},
		Invoke: func(_ context.Context, args agent.Arguments) (any, error) {
			if len(api.Value(c.dto.Course.Exercises)) == 0 {
				return "No exercises available", nil
			}
			id := args.Integer("exercise_id")
			exercise, ok := c.exercise(id)
			if !ok {
				return "Exercise not found", nil
			}
			text := api.TextOr(exercise.ProblemStatement, "No problem statement provided")
			active := c.currentEntityID()
			if c.switchTo != nil {
				active = &c.switchTo.EntityID
			}
			if mode := exerciseChatMode(exercise); mode != "" &&
				(mode != c.effectiveMode() || active == nil || *active != id) {
				text += fmt.Sprintf("\n\nNote: the exercise '%s' (ID %d) is not the active context of this chat. "+
					"If the student is asking about this exercise, call `switch_chat_context` with mode %q and entity_id %d before you answer. "+
					"Do not switch if the student only mentions it in passing or compares it with the active context.",
					exercise.Title, id, mode, id)
			}
			return text, nil
		},
	}
}
