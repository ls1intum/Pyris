package conversation

// This file tests how stored messages are read and described.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/tutortest"
)

// TestOnlyAnswersLoseSourceMarkers makes sure that code of a student stays as
// it is, even if it looks like a source marker.
func TestOnlyAnswersLoseSourceMarkers(t *testing.T) {
	message := func(sender api.IrisMessageRole) string {
		var contents []api.PyrisMessage_Contents_Item
		if err := json.Unmarshal([]byte(`[{"type":"text","textContent":"Copy arr[src:3] now"}]`), &contents); err != nil {
			t.Fatal(err)
		}
		text, _ := ModelMessage(api.PyrisMessage{Sender: sender, Contents: &contents}, true)["content"].(string)
		return text
	}
	if got := message(api.USER); got != "Copy arr[src:3] now" {
		t.Errorf("student code changed to %q", got)
	}
	if got := message(api.LLM); strings.Contains(got, "[src:") {
		t.Errorf("internal marker reached the model: %q", got)
	}
}

// TestStoredHistoryAcceptsLegacyJSONAndDropsMalformedContent makes sure that
// old or damaged messages in a stored conversation do not stop the chat.
func TestStoredHistoryAcceptsLegacyJSONAndDropsMalformedContent(t *testing.T) {
	const input = `{
		"settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test"},
		"chatMode":"COURSE_CHAT","user":{"id":7},"course":{"id":42},
		"chatHistory":[
			{"sender":"LLM","contents":[{"jsonContent":"broken"}]},
			{"sender":"USER","contents":[{"pdfFile":"dGVzdA==","prompt":{}}]},
			{"sender":"TOOL","contents":[{"toolContent":"missing call id"}]},
			{"sender":"LLM","contents":[{"json_content":"{\"type\":\"mcq\"}"}]},
			{"sender":"LLM","contents":[{"jsonContent":{"type":"mcq"}}]},
			{"sender":"USER","sentAt":"2025-12-25T10:15:36.609873202",
			 "contents":[{"toolName":"broken","toolContent":"missing call id","textContent":"Keep this text"}]}
		]
	}`
	request, err := api.Decode[api.ChatPipelineExecutionDTO](strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	history := WithContent(api.Value(request.ChatHistory))
	if len(history) != 3 {
		t.Fatalf("got %d entries, want both valid JSON messages and the text fallback", len(history))
	}
	if api.Value(FirstContent(history[2]).Text) != "Keep this text" || history[2].SentAt == nil || history[2].SentAt.Nanosecond() != 609873000 {
		t.Error("lost the original text or microsecond timestamp")
	}
	for _, message := range history[:2] {
		if got := string(FirstContent(message).JSON); got != `{"type":"mcq"}` {
			t.Errorf("unexpected structured content: %s", got)
		}
	}
}

// TestStoredQuizAndMarkersInHistory protects the words for quizzes, changes of
// the context, commands and suggestions, and makes sure that no internal number
// reaches the model.
func TestStoredQuizAndMarkersInHistory(t *testing.T) {
	history := tutortest.Decode[[]api.PyrisMessage](t, `[
		{"id":10,"sender":"USER","contents":[{"textContent":"Can you quiz me?"}]},
		{"id":11,"sender":"LLM","contents":[{"textContent":"Start here [src:1] [cite:L:8:2::::]"},
			{"jsonContent":{"type":"mcq-set","questions":[
				{"question":"First?", "options":[{"text":"A","correct":true},{"text":"B","correct":false}]},
				{"question":"Second?", "options":[{"text":"C","correct":false},{"text":"D","correct":true}]}
			], "responses":[{"questionIndex":1,"selectedIndex":0,"submitted":true}]}}]},
		{"id":14,"sender":"CTXSWAP","contents":[{"jsonContent":{"transition":"added","name":"Week 2","entityId":12}}]},
		{"id":15,"sender":"COMMAND","contents":[{"jsonContent":{"type":"pointOut","parameters":{"lectureUnitId":27,"page":3,"displayPage":8,"timestamp":60.4}}}]},
		{"id":16,"sender":"ARTIFACT","contents":[{"textContent":"Prior tutor suggestion."}]}
	]`)
	got := modeltext.JSON(ModelMessages("stable prompt", "older chat", history, "turn-specific context", true))
	for _, expected := range []string{
		"stable prompt", "Summary of the earlier conversation", "The student has not answered it yet.",
		"The student answered option 1 (incorrect).", "The student added the context 'Week 2'",
		"to the slide on page 8 and the video at 60s of lecture unit 27", "Previous suggestion: Prior tutor suggestion.",
		"turn-specific context",
	} {
		tutortest.AssertContains(t, got, expected)
	}
	if strings.Contains(got, "[src:") || strings.Contains(got, "[cite:") || strings.Contains(got, "page 3") {
		t.Errorf("internal marker in normalized history: %s", got)
	}
}
