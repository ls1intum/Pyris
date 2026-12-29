package struggle

// This file shows what a student is working on.

import (
	"maps"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// liveDiffTool returns the tool for the changes since the last submission. They
// show which part of the code the student works on, and whether a problem from
// the last build is already corrected.
func liveDiffTool(submission *api.ProgrammingSubmissionDTO) agent.Tool {
	const name = "local_vs_submitted_diff"
	return agent.ToolWithoutArguments(name, prompts.ToolDescription(name), func() any {
		return diffToSubmission(submission)
	})
}

// diffToSubmission returns the changes, or a sentence that there are none or
// that they are not known. The two must not be confused. Files that exist only
// in the working copy are not shown.
func diffToSubmission(submission *api.ProgrammingSubmissionDTO) string {
	const noChanges = "No code changes since the last submission (current working copy == submitted code)."
	const unavailable = "The last submitted code could not be read, so a diff of the working copy against it is unavailable (do not assume the live code equals the submitted code)."
	if submission == nil || !api.Value(submission.SubmittedRepositoryAvailable) {
		return unavailable
	}
	working := api.Value(submission.Repository)
	submitted := api.Value(submission.SubmittedRepository)
	var parts []string
	for _, path := range slices.Sorted(maps.Keys(submitted)) {
		if before, after := submitted[path], working[path]; before != after {
			text, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
				A: diffLines(before), B: diffLines(after), FromFile: "submitted/" + path, ToFile: "local/" + path, Context: 3,
			})
			if text != "" {
				parts = append(parts, text)
			}
		}
	}
	if len(parts) == 0 {
		return noChanges
	}
	return strings.Join(parts, "\n\n")
}

// diffLines returns the lines of a file for the comparison. A missing line feed
// at the end of a file is marked as Git does it. Without the mark, two lines of
// the result would be joined.
func diffLines(text string) []string {
	lines := pythontext.SplitLines(text)
	for i, line := range lines {
		if !strings.HasSuffix(line, "\n") && !strings.HasSuffix(line, "\r") {
			lines[i] = line + "\n\\ No newline at end of file\n"
		}
	}
	return lines
}
