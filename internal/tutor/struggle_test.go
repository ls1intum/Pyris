package tutor

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

func TestStruggleRoutesDecideHelpRequestAndClose(t *testing.T) {
	tests := []struct {
		intent   api.StruggleInterventionPipelineExecutionDTOIntent
		response string
		want     string
		fails    bool
	}{
		{api.Decide, `{"action":"active","message":"Trace the first iteration.","confidence":0.95,"anchor":{"file":"A.java","line":2},"inlineHint":"Trace this line."}`, `"inline_hint":"Trace this line."`, false},
		{api.Decide, `not JSON`, `"action":"silent"`, false},
		{api.HelpRequest, `{"action":"silent","rationale":"repeat"}`, `"rationale":"repeat"`, true},
		{api.HelpRequest, `{"action":"ambient","message":"Trace the first iteration.","confidence":0.7}`, `"action":"ambient"`, false},
		{api.ConfirmClose, `{"resolved":true,"closingSentence":"Nice work.","episodeLabel":"Loop resolved"}`, `"closing_sentence":"Nice work."`, false},
	}
	for i, tc := range tests {
		t.Run(fmt.Sprint(tc.intent, i), func(t *testing.T) {
			var calls int
			dto := apiJSON[api.StruggleInterventionPipelineExecutionDTO](t, `{
				"course":{"id":7,"name":"Computing"}, "settings":{"artemisBaseUrl":"https://artemis.invalid","selection":"LOCAL_AI"},
				"struggleSignal":{"alert":{"primaryBoundary":"TPS","severity":0.8,"path":"B","boundaryTypes":["TPS"]},"sessionSeconds":90,"trajectory":[{"t":80,"s":0.78}]},
				"episode":{"episodeId":"synthetic","isNew":false,"hints":[{"level":"C","text":"Earlier hint.","atSessionS":14.1}]},
				"programmingExercise":{"id":3,"problemStatement":"Check loop logic."},
				"programmingExerciseSubmission":{"id":2,"isPractice":true,"repository":{"A.java":"class A {\n    int i = 1;\n}"},"submittedRepository":{"A.java":"class A {\n    int i = 0;\n}"},"submittedRepositoryAvailable":true}
			}`)
			dto.Intent = &tc.intent
			model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
				calls++
				if !req.Role.Local {
					t.Errorf("wrong model setting %+v", req.Role)
				}
				assertContains(t, jsonText(req.Messages), "TPS (test stagnation:")
				assertContains(t, jsonText(req.Messages), "Earlier hint.")
				if calls == 1 {
					assertContains(t, jsonText(req.Tools), "local_vs_submitted_diff")
					return reply(req, "", llm.ToolCall{ID: "repo", Name: "local_vs_submitted_diff"},
						llm.ToolCall{ID: "file", Name: "file_lookup", Arguments: `{"file_path":"A.java"}`}), nil
				}
				assertContains(t, jsonText(req.Messages), "+++ local/A.java")
				assertContains(t, jsonText(req.Messages), "   2|     int i = 1;")
				return reply(req, tc.response), nil
			}}
			service := Service{models: model}
			fields, err := service.Struggle(context.Background(), dto, &recordingReporter{})
			if (err != nil) != tc.fails {
				t.Errorf("route error %v, want failure %v", err, tc.fails)
			}
			assertContains(t, jsonText(fields), tc.want)
			if len(fields["tokens"].([]llm.Usage)) != 2 {
				t.Errorf("wrong usage: %+v", fields["tokens"])
			}
		})
	}
}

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
