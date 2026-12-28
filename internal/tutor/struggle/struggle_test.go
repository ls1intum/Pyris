package struggle

// This file tests the pipeline and the reading of answers.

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
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/confidence"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/tutortest"
)

// TestStruggleRoutesDecideHelpRequestAndClose protects the three tasks with
// good and bad answers of the model, and that it can read the code before it
// decides.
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
			request := tutortest.Decode[api.StruggleInterventionPipelineExecutionDTO](t, `{
				"course":{"id":7,"name":"Computing"}, "settings":{"artemisBaseUrl":"https://artemis.invalid","selection":"LOCAL_AI"},
				"struggleSignal":{"alert":{"primaryBoundary":"TPS","severity":0.8,"path":"B","boundaryTypes":["TPS"]},"sessionSeconds":90,"trajectory":[{"t":80,"s":0.78}]},
				"episode":{"episodeId":"synthetic","isNew":false,"hints":[{"level":"C","text":"Earlier hint.","atSessionS":14.1}]},
				"programmingExercise":{"id":3,"problemStatement":"Check loop logic."},
				"programmingExerciseSubmission":{"id":2,"isPractice":true,"repository":{"A.java":"class A {\n    int i = 1;\n}"},"submittedRepository":{"A.java":"class A {\n    int i = 0;\n}"},"submittedRepositoryAvailable":true}
			}`)
			request.Intent = &tc.intent
			model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
				calls++
				if !modelRequest.Role.Local {
					t.Errorf("wrong model setting %+v", modelRequest.Role)
				}
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "TPS (test stagnation:")
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Earlier hint.")
				if calls == 1 {
					tutortest.AssertContains(t, modeltext.JSON(modelRequest.Tools), "local_vs_submitted_diff")
					return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "repo", Name: "local_vs_submitted_diff"},
						llm.ToolCall{ID: "file", Name: "file_lookup", Arguments: `{"file_path":"A.java"}`}), nil
				}
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "+++ local/A.java")
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "   2|     int i = 1;")
				return tutortest.Reply(modelRequest, tc.response), nil
			}}
			service := Service{Models: model}
			fields, err := service.Intervene(context.Background(), request, &tutortest.Reporter{})
			if (err != nil) != tc.fails {
				t.Errorf("route error %v, want failure %v", err, tc.fails)
			}
			tutortest.AssertContains(t, modeltext.JSON(fields), tc.want)
			if len(fields["tokens"].([]llm.Usage)) != 2 {
				t.Errorf("wrong usage: %+v", fields["tokens"])
			}
		})
	}
}

// TestTeachingPythonParity compares the results with those of the Python
// service for decisions, closed problems, confidences, changes and numbered
// files.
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
		gate := parseDecision(fixture.Output, fixture.Repo)
		fields := callback.Fields{
			"action": gate.action, "message": gate.message, "confidence": gate.confidence, "rationale": gate.rationale,
			"anchor": nil, "inline_hint": gate.inlineHint, "parse_failed": gate.parseFailed,
		}
		if gate.file != nil {
			fields["anchor"] = []any{*gate.file, *gate.line}
		}
		var expected callback.Fields
		_ = json.Unmarshal(fixture.Expected, &expected)
		if got, want := modeltext.JSON(fields), modeltext.JSON(expected); got != want {
			t.Errorf("gate %d: got %s, want %s", i, got, want)
		}
	}
	for i, fixture := range fixtures.Close {
		var expected callback.Fields
		_ = json.Unmarshal(fixture.Expected, &expected)
		if got, want := modeltext.JSON(closeFields(fixture.Output)), modeltext.JSON(expected); got != want {
			t.Errorf("confirm close %d: got %s, want %s", i, got, want)
		}
	}
	for i, fixture := range fixtures.Confidence {
		text, stated := confidence.FromAnswer(fixture.Output)
		var expected string
		var probability float64
		_ = json.Unmarshal(fixture.Expected[0], &expected)
		_ = json.Unmarshal(fixture.Expected[1], &probability)
		if text != expected || math.Abs(stated-probability) > 1e-12 {
			t.Errorf("verbal confidence %d: got %q, %f, want %q, %f", i, text, stated, expected, probability)
		}
	}
	for i, fixture := range fixtures.Logprobs {
		if got := confidence.FromLogprobs(fixture.Entries); math.Abs(got-fixture.Expected) > 1e-12 {
			t.Errorf("logprob %d: got %f, want %f", i, got, fixture.Expected)
		}
	}
	for i, fixture := range fixtures.Diff {
		if got := diffToSubmission(fixture.Submission); got != fixture.Expected {
			t.Errorf("diff %d: got %q, want %q", i, got, fixture.Expected)
		}
	}
	for i, fixture := range fixtures.Numbered {
		got, err := artemistools.FileLookup(fixture.Repo, true).Invoke(context.Background(), agent.Arguments{"file_path": fixture.Path})
		if err != nil || got != fixture.Expected {
			t.Errorf("numbered file %d: got %q, %v, want %q", i, got, err, fixture.Expected)
		}
	}
}
