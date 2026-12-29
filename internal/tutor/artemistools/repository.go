package artemistools

// This file shows the files of a submission.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// RepositoryFiles returns the tool for the list of files. repository contains
// the content by path.
func RepositoryFiles(repository map[string]string) agent.Tool {
	return agent.ToolWithoutArguments("repository_files", prompts.ToolDescription("repository_files"), func() any {
		if len(repository) == 0 {
			return "No repository content available."
		}
		names := slices.Sorted(maps.Keys(repository))
		for i := range names {
			names[i] = "- " + names[i]
		}
		return strings.Join(names, "\n------------\n")
	})
}

// FileLookup returns the tool for the content of one file. With numberLines,
// every line begins with its number. The model needs it to name a line exactly.
func FileLookup(repository map[string]string, numberLines bool) agent.Tool {
	description := prompts.ToolDescription("file_lookup")
	if numberLines {
		description = prompts.ToolDescription("file_lookup_numbered")
	}
	return agent.Tool{
		Name: "file_lookup", Description: description, Parameters: []agent.Parameter{{Name: "file_path", Type: "string"}},
		Invoke: func(_ context.Context, arguments agent.Arguments) (any, error) {
			if len(repository) == 0 {
				return "No repository content available. File content cannot be retrieved.", nil
			}
			path := arguments.Text("file_path")
			text, found := repository[path]
			if !found {
				return "File not found or does not exist in the repository.", nil
			}
			if numberLines {
				var numbered strings.Builder
				for i, line := range pythontext.SplitLines(text) {
					fmt.Fprintf(&numbered, "%4d| %s\n", i+1, strings.TrimRight(line, pythontext.LineTerminators))
				}
				text = strings.TrimSuffix(numbered.String(), "\n")
			}
			return path + ":\n" + text + "\n", nil
		},
	}
}
