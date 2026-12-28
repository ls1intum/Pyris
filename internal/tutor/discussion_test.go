package tutor

import (
	"context"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
)

func TestTutorSuggestionReplyDoesNotCreateAnotherArtifact(t *testing.T) {
	dto := apiJSON[api.CommunicationTutorSuggestionPipelineExecutionDTO](t, `{
		"chatMode":"COURSE_CHAT", "course":{"id":7,"name":"Computing"},
		"user":{"id":1}, "settings":{"artemisBaseUrl":"https://artemis.invalid","selection":"LOCAL_AI"},
		"post":{"id":2,"userID":10,"content":"What is recursion?","answers":[{"id":5,"userID":11,"redacted":true,"content":"HIDDEN"}]},
		"chatHistory":[{"sender":"ARTIFACT","contents":[{"textContent":"First suggestion."}]},
			{"sender":"USER","contents":[{"textContent":"Explain why."}]}]
	}`)
	model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		if !req.Role.Local || req.Role.Pipeline != "tutor_suggestion_pipeline" {
			t.Errorf("incorrect role: %+v", req.Role)
		}
		assertContains(t, jsonText(req.Messages), "What is recursion?")
		assertContains(t, jsonText(req.Messages), hiddenAnswer)
		assertContains(t, jsonText(req.Messages), "Previous suggestion: First suggestion.")
		if strings.Contains(jsonText(req.Messages), "HIDDEN") {
			t.Error("redacted post answer was sent to the model")
		}
		assertContains(t, jsonText(req.Tools), "get_last_artifact")
		return reply(req, `{"reply":"The student needs to identify the base case."}`), nil
	}}
	service := Service{models: model, retrieval: fakeMaterial{}}
	fields, err := service.Suggest(context.Background(), dto, &recordingReporter{})
	if err != nil || fields["result"] != "The student needs to identify the base case." || fields["artifact"] != nil {
		t.Errorf("tutor follow-up fields %+v, error %v", fields, err)
	}
	dto.ChatHistory = api.Ptr((*dto.ChatHistory)[:1])
	model.answer = func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		assertContains(t, jsonText(req.Messages), "The tutor asked for new suggestions.")
		return reply(req, `{"suggestions":"<ul><li>Trace the base case before the recursive calls.</li></ul>"}`), nil
	}
	service.models = model
	fields, err = service.Suggest(context.Background(), dto, &recordingReporter{})
	if err != nil || fields["result"] != nil || fields["artifact"] != "<ul><li>Trace the base case before the recursive calls.</li></ul>" {
		t.Errorf("regeneration fields %+v, error %v", fields, err)
	}
}

func TestAutonomousConfidenceModesAndNoResponse(t *testing.T) {
	dto := apiJSON[api.AutonomousTutorPipelineExecutionDTO](t, `{
		"course":{"id":7,"name":"Computing"}, "user":{"id":1},
		"settings":{"artemisBaseUrl":"https://artemis.invalid","streamResponse":true,"selection":"LOCAL_AI"},
		"post":{"id":2,"userID":10,"content":"Can you explain list iteration?"}
	}`)
	active := true
	model := scriptedModels{
		model: llm.Model{ID: "test", SupportsLogprobs: true, SupportsTopLogprobs: true},
		answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
			if req.TopLogprobs != 10 || !req.Logprobs || req.OnDelta != nil || !req.Role.Local {
				t.Errorf("bad confidence request %+v", req)
			}
			if strings.Contains(jsonText(req.Messages), "Probability:") {
				t.Error("asked a logprob model to verbalize confidence")
			}
			if !active {
				return reply(req, "NO_RESPONSE_NEEDED"), nil
			}
			result := reply(req, "First consider how the condition changes.")
			result.Logprobs = []llm.Logprob{{Token: "condition", Logprob: -0.07}, {Token: "changes", Logprob: -0.08}}
			return result, nil
		},
	}
	service := Service{models: model, retrieval: fakeMaterial{}}
	fields, err := service.Autonomous(context.Background(), dto, &recordingReporter{})
	if err != nil || fields["result"] != "First consider how the condition changes." || fields["confidence"].(float64) < 0.9 {
		t.Errorf("logprob autonomous fields %+v, error %v", fields, err)
	}
	active = false
	fields, err = service.Autonomous(context.Background(), dto, &recordingReporter{})
	if err != nil || fields["result"] != nil || fields["confidence"] != 0.0 {
		t.Errorf("no response fields %+v, error %v", fields, err)
	}
	service.models = scriptedModels{
		model: llm.Model{ID: "qwen3.8-27b"},
		answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
			assertContains(t, jsonText(req.Messages), "Probability:")
			return reply(req, "Guess: Try a base case.\nProbability: 79%"), nil
		},
	}
	fields, err = service.Autonomous(context.Background(), dto, &recordingReporter{})
	if err != nil || fields["result"] != "Try a base case." || fields["confidence"] != 0.79 {
		t.Errorf("verbal autonomous fields %+v, error %v", fields, err)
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
