package prompts

// This file contains the descriptions of the tools.

import (
	_ "embed"
	"encoding/json"
)

// toolDescriptionJSON is the file with the descriptions by the name of the
// tool.
//
//go:embed tool-descriptions.json
var toolDescriptionJSON []byte

// toolDescriptions is its content.
var toolDescriptions = func() map[string]string {
	var descriptions map[string]string
	if err := json.Unmarshal(toolDescriptionJSON, &descriptions); err != nil {
		panic(err)
	}
	return descriptions
}()

// ToolDescription returns the description of a tool. A missing one is a mistake
// in the code and causes a panic.
func ToolDescription(name string) string {
	if description := toolDescriptions[name]; description != "" {
		return description
	}
	panic("missing description for " + name)
}
