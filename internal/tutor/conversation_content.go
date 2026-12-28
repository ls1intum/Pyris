package tutor

import (
	"encoding/json"

	"github.com/ls1intum/Pyris/internal/api"
)

type storedContent struct {
	Text     *string
	JSON     json.RawMessage
	Image    string
	ToolText *string
}

func readContent(content api.PyrisMessage_Contents_Item) storedContent {
	raw, _ := content.MarshalJSON()
	var wire struct {
		Text     *string         `json:"textContent"`
		JSON     json.RawMessage `json:"jsonContent"`
		Image    string          `json:"pdfFile"`
		ToolText *string         `json:"toolContent"`
	}
	_ = json.Unmarshal(raw, &wire)
	if len(wire.JSON) > 0 && wire.JSON[0] == '"' {
		// Older Artemis versions sent structured content in a JSON string.
		var encoded string
		if err := json.Unmarshal(wire.JSON, &encoded); err == nil && json.Valid([]byte(encoded)) {
			wire.JSON = json.RawMessage(encoded)
		}
	}
	return storedContent{wire.Text, wire.JSON, wire.Image, wire.ToolText}
}

func firstContent(message api.PyrisMessage) storedContent {
	contents := api.Value(message.Contents)
	if len(contents) == 0 {
		return storedContent{}
	}
	return readContent(contents[0])
}
