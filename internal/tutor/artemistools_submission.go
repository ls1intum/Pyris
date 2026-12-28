package tutor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
)

func submissionDetailsTool(submission *api.ProgrammingSubmissionDTO) tool {
	return noArgTool("get_submission_details", describeTool("get_submission_details"), func() any {
		result := map[string]string{
			"submission_date": "No submission date is provided", "is_practice": "No is practice is provided",
			"build_failed": "No build failed is provided", "latest_result": "No latest result is provided",
		}
		if submission == nil {
			return result
		}
		if date := pythonDateTime(submission.Date); date != "" {
			result["submission_date"] = date
		}
		result["is_practice"] = pythonBool(submission.IsPractice)
		result["build_failed"] = pythonBool(submission.BuildFailed)
		if latest := submission.LatestResult; latest != nil {
			result["latest_result"] = jsonText(latest)
		}
		return result
	})
}

func feedbackTool(submission *api.ProgrammingSubmissionDTO) tool {
	return noArgTool("get_feedbacks", describeTool("get_feedbacks"), func() any {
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
			credits := strconv.FormatFloat(item.Credits, 'g', -1, 64)
			if !strings.ContainsAny(credits, ".e") {
				credits += ".0"
			}
			lines[i] = fmt.Sprintf("Case: %s.%s Credits: %s. Info: %s",
				pythonValue(item.TestCaseName), outcome, credits, pythonValue(item.Text))
		}
		return strings.Join(lines, "\n")
	})
}
