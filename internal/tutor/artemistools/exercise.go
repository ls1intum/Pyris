package artemistools

// This file shows one exercise.

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// isoDateTime returns a date in UTC, or fallback if it is missing.
func isoDateTime(date *time.Time, fallback string) string {
	if date == nil {
		return fallback
	}
	return strings.Replace(pythontext.DateTime(api.Ptr(date.UTC())), " ", "T", 1)
}

// ExerciseDates returns the tool for the start and the end of the exercise.
func ExerciseDates(start, end *time.Time) agent.Tool {
	return agent.ToolWithoutArguments("get_additional_exercise_details", prompts.ToolDescription("get_additional_exercise_details"), func() any {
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

// ProblemStatement returns the tool for the task of the exercise.
func ProblemStatement(statement *string) agent.Tool {
	return agent.ToolWithoutArguments("get_problem_statement", prompts.ToolDescription("get_problem_statement"), func() any {
		return api.TextOr(statement, "No problem statement provided")
	})
}

// ExampleSolution returns the tool for the solution of a text exercise. The
// chat with a student does not offer it.
func ExampleSolution(exercise *api.TextExerciseDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_example_solution", prompts.ToolDescription("get_example_solution"), func() any {
		return api.TextOr(exercise.ExampleSolution, "No example solution provided")
	})
}

// LastSuggestion returns the tool for the last suggestion to a tutor. Artemis
// stores it as a message of the sender ARTIFACT.
func LastSuggestion(history []api.PyrisMessage) agent.Tool {
	return agent.ToolWithoutArguments("get_last_artifact", prompts.ToolDescription("get_last_artifact"), func() any {
		for i := len(history) - 1; i >= 0; i-- {
			if message := history[i]; message.Sender == api.ARTIFACT {
				if text := conversation.FirstContent(message).Text; text != nil {
					return *text
				}
				return "Artifact message has no content."
			}
		}
		return "No artifact found in chat history."
	})
}
