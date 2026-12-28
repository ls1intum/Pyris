package ingest

import "testing"

func TestVideoFrameHasNoEmptyText(t *testing.T) {
	message := imageMessage("", "YWJj")
	content := message["content"].([]any)
	image := content[0].(map[string]any)["image_url"].(map[string]any)
	if len(content) != 1 || image["detail"] != "high" {
		t.Errorf("unexpected frame message %v", message)
	}
	if len(imageMessage("Lecture", "YWJj")["content"].([]any)) != 2 {
		t.Error("the slide context is missing")
	}
}
