package llm

// This file tests the messages with images.

import "testing"

// TestVideoFrameHasNoEmptyText protects video frames, which are sent without
// text. An empty text part would make the provider refuse the request.
func TestVideoFrameHasNoEmptyText(t *testing.T) {
	message := ImageMessage("", "YWJj")
	content := message["content"].([]any)
	image := content[0].(map[string]any)["image_url"].(map[string]any)
	if len(content) != 1 || image["detail"] != "high" {
		t.Errorf("unexpected frame message %v", message)
	}
	if len(ImageMessage("Lecture", "YWJj")["content"].([]any)) != 2 {
		t.Error("the slide context is missing")
	}
}
