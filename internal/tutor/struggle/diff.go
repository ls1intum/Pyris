package struggle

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

func liveDiffTool(submission *api.ProgrammingSubmissionDTO) agent.Tool {
	const name = "local_vs_submitted_diff"
	return agent.ToolWithoutArguments(name, prompts.ToolDescription(name), func() any {
		return localVsSubmittedDiff(submission)
	})
}

func localVsSubmittedDiff(submission *api.ProgrammingSubmissionDTO) string {
	const noChanges = "No code changes since the last submission (current working copy == submitted code)."
	const unavailable = "The last submitted code could not be read, so a diff of the working copy against it is unavailable (do not assume the live code equals the submitted code)."
	if submission == nil || !api.Value(submission.SubmittedRepositoryAvailable) {
		return unavailable
	}
	local := api.Value(submission.Repository)
	submitted := api.Value(submission.SubmittedRepository)
	var parts []string
	for _, path := range slices.Sorted(maps.Keys(submitted)) {
		if before, after := submitted[path], local[path]; before != after {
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

func diffLines(text string) []string {
	lines := pythontext.SplitLines(text)
	// Preserve the distinction between "code" and "code\n". The marker is
	// inserted in the un-terminated input block, so the difflib writer can
	// never run the following addition into the previous deletion.
	for i, line := range lines {
		if !strings.HasSuffix(line, "\n") && !strings.HasSuffix(line, "\r") {
			lines[i] = line + "\n\\ No newline at end of file\n"
		}
	}
	return lines
}
