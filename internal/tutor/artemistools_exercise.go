package tutor

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

func isoDateTime(date *time.Time, fallback string) string {
	if date == nil {
		return fallback
	}
	return strings.Replace(pythonDateTime(api.Ptr(date.UTC())), " ", "T", 1)
}

func exerciseDetailsTool(start, end *time.Time) tool {
	return noArgTool("get_additional_exercise_details", describeTool("get_additional_exercise_details"), func() any {
		var dueOver *bool
		if end != nil {
			dueOver = api.Ptr(end.Before(time.Now()))
		}
		return map[string]any{
			"start_date":    isoDateTime(start, "No start date provided"),
			"end_date":      isoDateTime(end, "No end date provided"),
			"due_date_over": dueOver,
		}
	})
}

func problemStatementTool(statement *string) tool {
	return noArgTool("get_problem_statement", describeTool("get_problem_statement"), func() any {
		return textOr(statement, "No problem statement provided")
	})
}

func exampleSolutionTool(exercise *api.TextExerciseDTO) tool {
	return noArgTool("get_example_solution", describeTool("get_example_solution"), func() any {
		return textOr(exercise.ExampleSolution, "No example solution provided")
	})
}

func lastArtifactTool(history []api.PyrisMessage) tool {
	return noArgTool("get_last_artifact", describeTool("get_last_artifact"), func() any {
		for i := len(history) - 1; i >= 0; i-- {
			if message := history[i]; message.Sender == api.ARTIFACT {
				if text := firstContent(message).Text; text != nil {
					return *text
				}
				return "Artifact message has no content."
			}
		}
		return "No artifact found in chat history."
	})
}
