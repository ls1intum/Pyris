package tutor

import (
	"context"
	"fmt"

	"github.com/ls1intum/Pyris/internal/api"
)

func (c *chatRun) chatTools(history []api.PyrisMessage) []tool {
	tools := make([]tool, 0, 16)
	if c.material.allowLecture {
		tools = append(tools, c.material.lectureTool())
	}
	if lectures := api.Value(c.dto.Course.Lectures); len(lectures) != 0 {
		tools = append(tools, lectureListTool(lectures))
	}
	if c.material.allowLecture {
		if c.view.combinedUnit > 0 {
			tools = append(tools, c.view.pointOutTool(&c.material))
		}
		if len(c.view.blocks) != 0 {
			tools = append(tools, c.view.currentPositionTool())
		}
	}
	if c.material.allowFAQ {
		tools = append(tools, c.material.faqTool())
	}
	submission := c.dto.ProgrammingExerciseSubmission
	id, _, _, _, start, end := c.exerciseDetails()
	tools = append(tools, courseDetailsTool(c.dto.Course, false), exerciseListTool(api.Value(c.dto.Course.Exercises)),
		c.otherExerciseStatement(), c.originalExerciseTool(submissionDetailsTool(submission)))
	if id != 0 {
		tools = append(tools, c.originalExerciseTool(exerciseDetailsTool(start, end)))
	}
	tools = append(tools, c.originalExerciseTool(buildLogsTool(submission)), c.originalExerciseTool(feedbackTool(submission)))
	if submission != nil {
		repository := api.Value(submission.Repository)
		tools = append(tools, c.originalExerciseTool(repositoryTool(repository)), c.originalExerciseTool(fileLookupTool(repository, false)))
	}
	if c.dto.ProgrammingExercise == nil && c.dto.TextExercise == nil {
		tools = append(tools, c.quizTool(history))
	}
	return append(tools, c.contextSwitchTool())
}

func (c *chatRun) originalExerciseTool(t tool) tool {
	invoke := t.invoke
	t.invoke = func(ctx context.Context, args toolArguments) (any, error) {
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
	switch exerciseType(exercise.Type) {
	case "PROGRAMMING":
		return api.PROGRAMMINGEXERCISECHAT
	case "TEXT":
		return api.TEXTEXERCISECHAT
	default:
		return ""
	}
}

func (c *chatRun) otherExerciseStatement() tool {
	const name = "get_exercise_problem_statement"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{{name: "exercise_id", kind: "integer"}},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			if len(api.Value(c.dto.Course.Exercises)) == 0 {
				return "No exercises available", nil
			}
			id := args.integer("exercise_id")
			exercise, ok := c.exercise(id)
			if !ok {
				return "Exercise not found", nil
			}
			text := textOr(exercise.ProblemStatement, "No problem statement provided")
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
