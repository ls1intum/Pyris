package artemistools

// This file shows the result of a submission.

import (
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// SubmissionDetails returns the tool for the date and the result of a
// submission, which can be nil.
func SubmissionDetails(submission *api.ProgrammingSubmissionDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_submission_details", prompts.ToolDescription("get_submission_details"), func() any {
		result := map[string]string{
			"submission_date": "No submission date is provided", "is_practice": "No is practice is provided",
			"build_failed": "No build failed is provided", "latest_result": "No latest result is provided",
		}
		if submission == nil {
			return result
		}
		if date := pythontext.DateTime(submission.Date); date != "" {
			result["submission_date"] = date
		}
		result["is_practice"] = pythontext.Bool(submission.IsPractice)
		result["build_failed"] = pythontext.Bool(submission.BuildFailed)
		if latest := submission.LatestResult; latest != nil {
			result["latest_result"] = modeltext.JSON(latest)
		}
		return result
	})
}

// Feedback returns the tool for the results of the tests. It says explicitly
// whether an entry is a test and whether it has passed.
func Feedback(submission *api.ProgrammingSubmissionDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_feedbacks", prompts.ToolDescription("get_feedbacks"), func() any {
		if submission == nil || submission.LatestResult == nil {
			return "No feedbacks available."
		}
		feedback := api.Value(submission.LatestResult.Feedbacks)
		if len(feedback) == 0 {
			return "No feedbacks."
		}
		lines := make([]string, len(feedback))
		for i, item := range feedback {
			var outcome string
			switch {
			case item.HasTestCase == nil:
				// Old Artemis versions did not report whether this was a test.
			case !*item.HasTestCase:
				outcome = " non-test feedback."
			case item.Positive == nil:
				outcome = " NOT EXECUTED (test case)."
			case *item.Positive:
				outcome = " PASS (test case)."
			default:
				outcome = " FAIL (test case)."
			}
			lines[i] = fmt.Sprintf("Case: %s.%s Credits: %s. Info: %s",
				pythontext.Value(item.TestCaseName), outcome, pythontext.Float(item.Credits), pythontext.Value(item.Text))
		}
		return strings.Join(lines, "\n")
	})
}
