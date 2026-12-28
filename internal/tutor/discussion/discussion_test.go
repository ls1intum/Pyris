package discussion

// This file tests both pipelines with prepared answers of a model.

import (
	"context"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/tutortest"
)

// TestTutorSuggestionReplyDoesNotCreateAnotherArtifact makes sure that an
// answer to the tutor is not shown as a new suggestion, that a request for a
// new one returns it, and that a hidden answer stays hidden.
func TestTutorSuggestionReplyDoesNotCreateAnotherArtifact(t *testing.T) {
	request := tutortest.Decode[api.CommunicationTutorSuggestionPipelineExecutionDTO](t, `{
		"chatMode":"COURSE_CHAT", "course":{"id":7,"name":"Computing"},
		"user":{"id":1}, "settings":{"artemisBaseUrl":"https://artemis.invalid","selection":"LOCAL_AI"},
		"post":{"id":2,"userID":10,"content":"What is recursion?","answers":[{"id":5,"userID":11,"redacted":true,"content":"HIDDEN"}]},
		"chatHistory":[{"sender":"ARTIFACT","contents":[{"textContent":"First suggestion."}]},
			{"sender":"USER","contents":[{"textContent":"Explain why."}]}]
	}`)
	model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if !modelRequest.Role.Local || modelRequest.Role.Pipeline != "tutor_suggestion_pipeline" {
			t.Errorf("incorrect role: %+v", modelRequest.Role)
		}
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "What is recursion?")
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), hiddenAnswerNotice)
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Previous suggestion: First suggestion.")
		if strings.Contains(modeltext.JSON(modelRequest.Messages), "HIDDEN") {
			t.Error("redacted post answer was sent to the model")
		}
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Tools), "get_last_artifact")
		return tutortest.Reply(modelRequest, `{"reply":"The student needs to identify the base case."}`), nil
	}}
	service := Service{Models: model, Retrieval: tutortest.Retrieval{}}
	fields, err := service.SuggestReply(context.Background(), request, &tutortest.Reporter{})
	if err != nil || fields["result"] != "The student needs to identify the base case." || fields["artifact"] != nil {
		t.Errorf("tutor follow-up fields %+v, error %v", fields, err)
	}
	request.ChatHistory = api.Ptr((*request.ChatHistory)[:1])
	model.OnChat = func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "The tutor asked for new suggestions.")
		return tutortest.Reply(modelRequest, `{"suggestions":"<ul><li>Trace the base case before the recursive calls.</li></ul>"}`), nil
	}
	service.Models = model
	fields, err = service.SuggestReply(context.Background(), request, &tutortest.Reporter{})
	if err != nil || fields["result"] != nil || fields["artifact"] != "<ul><li>Trace the base case before the recursive calls.</li></ul>" {
		t.Errorf("regeneration fields %+v, error %v", fields, err)
	}
}

// TestAutonomousConfidenceModesAndNoResponse protects both ways to get the
// confidence, and that no answer is returned if none is needed.
func TestAutonomousConfidenceModesAndNoResponse(t *testing.T) {
	request := tutortest.Decode[api.AutonomousTutorPipelineExecutionDTO](t, `{
		"course":{"id":7,"name":"Computing"}, "user":{"id":1},
		"settings":{"artemisBaseUrl":"https://artemis.invalid","streamResponse":true,"selection":"LOCAL_AI"},
		"post":{"id":2,"userID":10,"content":"Can you explain list iteration?"}
	}`)
	active := true
	model := tutortest.Models{
		Model: llm.Model{ID: "test", SupportsLogprobs: true, SupportsTopLogprobs: true},
		OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			if modelRequest.TopLogprobs != 10 || !modelRequest.Logprobs || modelRequest.OnDelta != nil || !modelRequest.Role.Local {
				t.Errorf("bad confidence request %+v", modelRequest)
			}
			if strings.Contains(modeltext.JSON(modelRequest.Messages), "Probability:") {
				t.Error("asked a logprob model to verbalize confidence")
			}
			if !active {
				return tutortest.Reply(modelRequest, "NO_RESPONSE_NEEDED"), nil
			}
			result := tutortest.Reply(modelRequest, "First consider how the condition changes.")
			result.Logprobs = []llm.Logprob{{Token: "condition", Logprob: -0.07}, {Token: "changes", Logprob: -0.08}}
			return result, nil
		},
	}
	service := Service{Models: model, Retrieval: tutortest.Retrieval{}}
	fields, err := service.AnswerPost(context.Background(), request, &tutortest.Reporter{})
	if err != nil || fields["result"] != "First consider how the condition changes." || fields["confidence"].(float64) < 0.9 {
		t.Errorf("logprob autonomous fields %+v, error %v", fields, err)
	}
	active = false
	fields, err = service.AnswerPost(context.Background(), request, &tutortest.Reporter{})
	if err != nil || fields["result"] != nil || fields["confidence"] != 0.0 {
		t.Errorf("no response fields %+v, error %v", fields, err)
	}
	service.Models = tutortest.Models{
		Model: llm.Model{ID: "qwen3.8-27b"},
		OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Probability:")
			return tutortest.Reply(modelRequest, "Guess: Try a base case.\nProbability: 79%"), nil
		},
	}
	fields, err = service.AnswerPost(context.Background(), request, &tutortest.Reporter{})
	if err != nil || fields["result"] != "Try a base case." || fields["confidence"] != 0.79 {
		t.Errorf("verbal autonomous fields %+v, error %v", fields, err)
	}
}

// TestTutorSuggestionShapes protects the forms in which a model returns its
// answer.
func TestTutorSuggestionShapes(t *testing.T) {
	for _, tc := range []struct{ text, result, artifact string }{
		{`{"reply":"a","suggestions":"b"}`, "a", "b"},
		{"```json\n{\"suggestions\":\"b\"}", "", "b"},
		{`{"reply":{"text":"a"},"suggestions":"b"}`, "", "b"},
		{"Plain answer", "", "Plain answer"},
	} {
		fields := suggestionFields(tc.text)
		result, _ := fields["result"].(string)
		if result != tc.result || fields["artifact"] != tc.artifact {
			t.Errorf("%s: %v", tc.text, fields)
		}
	}
}
