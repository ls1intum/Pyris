package prompts

import (
	_ "embed"
	"encoding/json"
)

//go:embed tool-descriptions.json
var toolDescriptionJSON []byte

var toolDescriptions = func() map[string]string {
	var descriptions map[string]string
	if err := json.Unmarshal(toolDescriptionJSON, &descriptions); err != nil {
		panic(err)
	}
	return descriptions
}()

func ToolDescription(name string) string {
	if description := toolDescriptions[name]; description != "" {
		return description
	}
	panic("missing description for " + name)
}
