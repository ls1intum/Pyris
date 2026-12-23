package tutor

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

func TestTeachingPythonParity(t *testing.T) {
	// Captured directly from 8bc9473 Python parsers, confidence scoring and
	// exercise tools using synthetic submissions and known model outputs.
	var fixtures struct {
		Gate []struct {
			Output   string
			Repo     map[string]string
			Expected json.RawMessage
		}
		Close []struct {
			Output   string
			Expected json.RawMessage
		}
		Confidence []struct {
			Output   string
			Expected []json.RawMessage
		}
		Logprobs []struct {
			Entries  []llm.Logprob
			Expected float64
		}
		Diff []struct {
			Submission *api.ProgrammingSubmissionDTO
			Expected   string
		}
		Numbered []struct {
			Path     string
			Repo     map[string]string
			Expected string
		}
	}
	data, err := os.ReadFile("testdata/teaching-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for i, fixture := range fixtures.Gate {
		gate := parseStruggleGate(fixture.Output, fixture.Repo)
		fields := callback.Fields{
			"action": gate.action, "message": gate.message, "confidence": gate.confidence, "rationale": gate.rationale,
			"anchor": nil, "inline_hint": gate.inlineHint, "parse_failed": gate.parseFailed,
		}
		if gate.file != nil {
			fields["anchor"] = []any{*gate.file, *gate.line}
		}
		var expected callback.Fields
		_ = json.Unmarshal(fixture.Expected, &expected)
		if got, want := jsonText(fields), jsonText(expected); got != want {
			t.Errorf("gate %d: got %s, want %s", i, got, want)
		}
	}
	for i, fixture := range fixtures.Close {
		var expected callback.Fields
		_ = json.Unmarshal(fixture.Expected, &expected)
		if got, want := jsonText(parseConfirmClose(fixture.Output)), jsonText(expected); got != want {
			t.Errorf("confirm close %d: got %s, want %s", i, got, want)
		}
	}
	for i, fixture := range fixtures.Confidence {
		text, p := parseConfidence(fixture.Output)
		var expected string
		var probability float64
		_ = json.Unmarshal(fixture.Expected[0], &expected)
		_ = json.Unmarshal(fixture.Expected[1], &probability)
		if text != expected || math.Abs(p-probability) > 1e-12 {
			t.Errorf("verbal confidence %d: got %q, %f, want %q, %f", i, text, p, expected, probability)
		}
	}
	for i, fixture := range fixtures.Logprobs {
		if got := logprobConfidence(fixture.Entries); math.Abs(got-fixture.Expected) > 1e-12 {
			t.Errorf("logprob %d: got %f, want %f", i, got, fixture.Expected)
		}
	}
	for i, fixture := range fixtures.Diff {
		if got := localVsSubmittedDiff(fixture.Submission); got != fixture.Expected {
			t.Errorf("diff %d: got %q, want %q", i, got, fixture.Expected)
		}
	}
	for i, fixture := range fixtures.Numbered {
		got, err := fileLookupTool(fixture.Repo, true).invoke(context.Background(), toolArguments{"file_path": fixture.Path})
		if err != nil || got != fixture.Expected {
			t.Errorf("numbered file %d: got %q, %v, want %q", i, got, err, fixture.Expected)
		}
	}
}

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
	dto, err := api.Decode[api.ChatPipelineExecutionDTO](strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	history := filterHistory(api.Value(dto.ChatHistory))
	if len(history) != 3 {
		t.Fatalf("got %d entries, want both valid JSON messages and the text fallback", len(history))
	}
	if api.Value(firstContent(history[2]).Text) != "Keep this text" || history[2].SentAt == nil || history[2].SentAt.Nanosecond() != 609873000 {
		t.Error("lost the original text or microsecond timestamp")
	}
	for _, message := range history[:2] {
		if got := string(firstContent(message).JSON); got != `{"type":"mcq"}` {
			t.Errorf("unexpected structured content: %s", got)
		}
	}
}

func TestStoredQuizAndMarkersInHistory(t *testing.T) {
	history := apiJSON[[]api.PyrisMessage](t, `[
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
	got := jsonText(promptHistory("stable prompt", "older chat", history, "turn-specific context", true))
	for _, expected := range []string{
		"stable prompt", "Summary of the earlier conversation", "The student has not answered it yet.",
		"The student answered option 1 (incorrect).", "The student added the context 'Week 2'",
		"to the slide on page 8 and the video at 60s of lecture unit 27", "Previous suggestion: Prior tutor suggestion.",
		"turn-specific context",
	} {
		assertContains(t, got, expected)
	}
	if strings.Contains(got, "[src:") || strings.Contains(got, "[cite:") || strings.Contains(got, "page 3") {
		t.Errorf("internal marker in normalized history: %s", got)
	}
}

func TestQuizParserPythonParity(t *testing.T) {
	// Captured from McqGenerationPipeline._extract_and_validate_json at 8bc9473.
	var fixtures []struct {
		Raw      string
		Expected map[string]any
	}
	data, err := os.ReadFile("testdata/quiz-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for i, fixture := range fixtures {
		got, err := parseQuizQuestion(fixture.Raw)
		if fixture.Expected == nil {
			if err == nil {
				t.Errorf("quiz fixture %d: unexpected success %q", i, jsonText(got))
			}
			continue
		}
		if err != nil || jsonText(got) != jsonText(fixture.Expected) {
			var normalized map[string]any
			_ = json.Unmarshal([]byte(jsonText(got)), &normalized)
			if err != nil || jsonText(normalized) != jsonText(fixture.Expected) {
				t.Errorf("quiz fixture %d: got %s, error %v, want %s", i, jsonText(normalized), err, jsonText(fixture.Expected))
			}
		}
	}
}
