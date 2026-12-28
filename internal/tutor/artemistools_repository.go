package tutor

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func repositoryTool(repository map[string]string) tool {
	return noArgTool("repository_files", describeTool("repository_files"), func() any {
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

func fileLookupTool(repository map[string]string, numberLines bool) tool {
	description := describeTool("file_lookup")
	if numberLines {
		description = describeTool("file_lookup_numbered")
	}
	return tool{
		name: "file_lookup", description: description, parameters: []toolParameter{{name: "file_path", kind: "string"}},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			if len(repository) == 0 {
				return "No repository content available. File content cannot be retrieved.", nil
			}
			path := args.text("file_path")
			text, found := repository[path]
			if !found {
				return "File not found or does not exist in the repository.", nil
			}
			if numberLines {
				var numbered strings.Builder
				for i, line := range splitLines(text) {
					fmt.Fprintf(&numbered, "%4d| %s\n", i+1, strings.TrimRight(line, lineTerminators))
				}
				text = strings.TrimSuffix(numbered.String(), "\n")
			}
			return path + ":\n" + text + "\n", nil
		},
	}
}
