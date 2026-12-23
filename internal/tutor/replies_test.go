package tutor

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
)

func TestCompetenciesFromLooseJSON(t *testing.T) {
	const text = `Here are {two} suggestions:

{"title": "Fundamentals of Object Oriented Programming", "description": "Explain \"objects\" {and} classes.
	- Fields
	- Methods", "taxonomy": "UNDERSTAND"}

[{"title": "Sorting", "description": "Compare algorithms.", "taxonomy": "ANALYZE"},
 {"title": "Unknown level", "description": "x", "taxonomy": "MASTER"},
 {"title": "No description", "taxonomy": "APPLY"},
 {"title": "Third", "description": "x", "taxonomy": "APPLY"}]`
	got := parseCompetencies(text, 2)
	if len(got) != 2 || got[0].Title != "Fundamentals of Object Oriented Programming" || got[1].Title != "Sorting" ||
		got[0].Description != "Explain \"objects\" {and} classes.\n\t- Fields\n\t- Methods" || got[0].Taxonomy != api.UNDERSTAND {
		t.Errorf("unexpected competencies %+v", got)
	}
	for _, broken := range []string{"", "none", `{"title": "a`, "{{{", `{"title": 1}`} {
		if got := parseCompetencies(broken, 2); len(got) != 0 {
			t.Errorf("%q: %+v", broken, got)
		}
	}
}

func TestSchemaKeepsDeclaredOrder(t *testing.T) {
	schema, err := json.Marshal(tool{name: "switch_chat_context", parameters: []toolParameter{
		{name: "mode", kind: "string"}, {name: "entity_id", kind: "integer", optional: true},
	}}.schema(true))
	if err != nil || !strings.Contains(string(schema),
		`"properties":{"mode":{"type":"string"},"entity_id":{"anyOf":[{"type":"integer"},{"type":"null"}]}},"required":["mode","entity_id"]`) {
		t.Errorf("%s, %v", schema, err)
	}
	if empty, err := json.Marshal(tool{name: "none"}.schema(false)); err != nil || !strings.Contains(string(empty), `"properties":{},"required":[]`) {
		t.Errorf("%s, %v", empty, err)
	}
}

func TestTutorSuggestionShapes(t *testing.T) {
	for _, tc := range []struct{ text, result, artifact string }{
		{`{"reply":"a","suggestions":"b"}`, "a", "b"},
		{"```json\n{\"suggestions\":\"b\"}", "", "b"},
		{`{"reply":{"text":"a"},"suggestions":"b"}`, "", "b"},
		{"Plain answer", "", "Plain answer"},
	} {
		fields := tutorSuggestionFields(tc.text)
		result, _ := fields["result"].(string)
		if result != tc.result || fields["artifact"] != tc.artifact {
			t.Errorf("%s: %v", tc.text, fields)
		}
	}
}

func TestOnlyAnswersLoseSourceMarkers(t *testing.T) {
	message := func(sender api.IrisMessageRole) string {
		var contents []api.PyrisMessage_Contents_Item
		if err := json.Unmarshal([]byte(`[{"type":"text","textContent":"Copy arr[src:3] now"}]`), &contents); err != nil {
			t.Fatal(err)
		}
		text, _ := historyMessage(api.PyrisMessage{Sender: sender, Contents: &contents}, true)["content"].(string)
		return text
	}
	if got := message(api.USER); got != "Copy arr[src:3] now" {
		t.Errorf("student code changed to %q", got)
	}
	if got := message(api.LLM); strings.Contains(got, "[src:") {
		t.Errorf("internal marker reached the model: %q", got)
	}
}
