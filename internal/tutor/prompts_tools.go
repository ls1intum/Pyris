package tutor

import (
	_ "embed"
	"encoding/json"
)

//go:embed prompts/tool-descriptions.json
var toolDescriptionJSON []byte

var toolDescriptions = func() map[string]string {
	var descriptions map[string]string
	if err := json.Unmarshal(toolDescriptionJSON, &descriptions); err != nil {
		panic(err)
	}
	return descriptions
}()

func describeTool(name string) string {
	if description := toolDescriptions[name]; description != "" {
		return description
	}
	panic("missing description for " + name)
}
