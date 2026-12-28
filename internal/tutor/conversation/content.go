package conversation

// This file reads the content of a message.

import (
	"encoding/json"

	"github.com/ls1intum/Pyris/internal/api"
)

// Content is one part of a message. Usually only one field is set.
type Content struct {
	Text *string
	// JSON is structured content, for example a quiz.
	JSON json.RawMessage
	// Image is a JPEG in Base64. The field on the wire is called pdfFile.
	Image string
	// ToolText is the result of a tool from an earlier answer.
	ToolText *string
}

// ReadContent reads one part of a message. Unknown content results in empty
// fields.
func ReadContent(content api.PyrisMessage_Contents_Item) Content {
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
	return Content{wire.Text, wire.JSON, wire.Image, wire.ToolText}
}

// FirstContent returns the first part, or an empty one.
func FirstContent(message api.PyrisMessage) Content {
	contents := api.Value(message.Contents)
	if len(contents) == 0 {
		return Content{}
	}
	return ReadContent(contents[0])
}
