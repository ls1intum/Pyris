package chat

// This file tests whole answers with prepared replies of the models.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/materialtools"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/quiz"
	"github.com/ls1intum/Pyris/internal/tutor/tutortest"
)

// TestCourseChatRAGAndStreaming follows a question in a course through two
// searches to the answer with citations, the title and the follow-up questions.
// It protects the order of the callbacks, the cost, and that no marker appears
// in a draft.
func TestCourseChatRAGAndStreaming(t *testing.T) {
	request := tutortest.Decode[api.ChatPipelineExecutionDTO](t, `{
		"chatMode":"COURSE_CHAT","course":{"id":7,"name":"Algorithms"},
		"user":{"id":1,"langKey":"de"},"settings":{"artemisBaseUrl":"https://artemis.invalid","streamResponse":true},
		"chatHistory":[{"id":10,"sender":"USER","contents":[{"textContent":"Where can I read about the base case?"}]}]
	}`)
	model := tutortest.Models{Model: llm.Model{Type: "openai_chat", StrictTools: true}}
	mainCalls := 0
	model.OnChat = func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		switch modelRequest.Role.Pipeline {
		case "chat_pipeline":
			mainCalls++
			if modelRequest.OnDelta == nil || modelRequest.OnReset == nil {
				t.Fatal("course chat did not request streaming")
			}
			if mainCalls == 1 {
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Tools), `"strict":true`)
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Tools), "in German, the language of the course material")
				modelRequest.OnDelta("I will look at the course material.")
				answer := tutortest.Reply(modelRequest, "I will look at the course material. [src:45]", llm.ToolCall{
					ID: "lecture", Name: "lecture_content_retrieval", Arguments: `{"query":"base case recursion"}`,
				})
				answer.Message = agent.AssistantToolMessage(answer)
				answer.Message["reasoning_content"] = "run-local reasoning"
				return answer, nil
			}
			if mainCalls == 2 {
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "run-local reasoning")
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Source id: [src:1]")
				return tutortest.Reply(modelRequest, "I will look at the course material. [src:45]", llm.ToolCall{
					ID: "faq", Name: "faq_content_retrieval", Arguments: `{"query":"exam registration deadline"}`,
				}), nil
			}
			for _, delta := range []string{"The base case keeps recursion finite. ", "[sr", "c:1]", " The FAQ gives the exam deadline. ", "[src:", "2]", " [MCQ", "_RESULT]"} {
				modelRequest.OnDelta(delta)
			}
			return tutortest.Reply(modelRequest, "The base case keeps recursion finite. [src:1] The FAQ gives the exam deadline. [src:2] [src:99]"), nil
		case "citation_pipeline":
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "English")
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Source 1")
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Source 2")
			return tutortest.Reply(modelRequest, `{"labels":[{"source":1,"keyword":"Base: [case]","summary":"A safe definition"}]}`), nil
		case "session_title_generation_pipeline":
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Current title:")
			return tutortest.Reply(modelRequest, `{"decision":"update","title":"Recursion and dates"}`), nil
		case "interaction_suggestion_pipeline":
			if modelRequest.Role.Variant != "course" || modelRequest.Role.Local {
				t.Errorf("bad suggestions role %+v", modelRequest.Role)
			}
			return tutortest.Reply(modelRequest, `{"questions":["   "," Why use a base case?  ","When is the exam?","extra"]}`), nil
		default:
			return llm.ChatResult{}, fmt.Errorf("unexpected role %+v", modelRequest.Role)
		}
	}
	retrieval := tutortest.Retrieval{Lectures: true, FAQs: true, Language: "Deutsch."}
	retrieval.OnRetrieveLecture = func(_ context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
		if scope.CourseID != 7 || scope.BaseURL != "https://artemis.invalid" || query != "base case recursion" || local {
			t.Errorf("unexpected scope %+v, query %q, local %v", scope, query, local)
		}
		return material.LectureContent{PageChunks: []material.Passage{{
			UUID: "slide", LectureUnitID: 8, LectureUnitName: "Recursion", LectureID: 6, LectureName: "Basics",
			PageNumber: api.Ptr(3), DisplayPageNumber: api.Ptr(1), Text: "Recursion terminates at the base case.",
		}}}, nil
	}
	retrieval.OnRetrieveFAQs = func(scope material.Scope, query string, limit int, alpha float64, local bool) []material.FAQ {
		if scope.CourseID != 7 || query != "exam registration deadline" || limit != 10 || alpha != 0.9 || local {
			t.Errorf("unexpected FAQ lookup %+v, %q, %d, %f, %v", scope, query, limit, alpha, local)
		}
		return []material.FAQ{{FAQID: 40, QuestionTitle: "When is the exam?", QuestionAnswer: "Registration closes on Friday."}}
	}

	reporter := &tutortest.Reporter{}
	service := Service{Models: model, Retrieval: retrieval}
	finalFields, err := service.Answer(context.Background(), request, "", reporter)
	if err != nil {
		t.Fatal(err)
	}
	if len(reporter.Updates) != 4 || len(reporter.Frames) != 4 || reporter.Resets != 2 {
		t.Fatalf("unexpected callback ordering: updates %d, progress %d, resets %d", len(reporter.Updates), len(reporter.Frames), reporter.Resets)
	}
	if text := reporter.Updates[1]["result"]; text != "I will look at the course material." {
		t.Errorf("narration = %#v", text)
	}
	answer := reporter.Final()
	result, _ := answer["result"].(string)
	tutortest.AssertContains(t, result, "[cite:L:8:3:::Base - (case):A safe definition]")
	tutortest.AssertContains(t, result, "[cite:F:40:::::]")
	if strings.Contains(result, "[src:") {
		t.Errorf("source markers leaked into the final answer: %q", result)
	}
	for _, draft := range reporter.Drafts {
		if strings.Contains(draft, "[sr") || strings.Contains(draft, "[MCQ") {
			t.Errorf("internal marker in draft %q", draft)
		}
	}
	activities := answer["messageActivities"].([]agent.Activity)
	if len(activities) != 2 || activities[0].Detail != "base case recursion" || activities[1].Result != "1 FAQs" || activities[0].State != "FINISHED" {
		t.Errorf("bad message activities: %#v", activities)
	}
	if got := reporter.Updates[3]["sessionTitle"]; got != "Recursion and dates" {
		t.Errorf("bad title callback: %#v", got)
	}
	if got := modeltext.JSON(reporter.Updates[3]["suggestions"]); got != `["Why use a base case?","When is the exam?"]` {
		t.Errorf("bad suggestions callback: %s", got)
	}
	if tokens := finalFields["tokens"].([]llm.Usage); len(tokens) != 6 || len(answer["tokens"].([]llm.Usage)) != 4 {
		t.Errorf("final usage %#v, answer usage %#v", tokens, answer["tokens"])
	}
}

// TestLecturePointOutUsesDeckIndexAndInvalidatesLiveView makes sure that the
// position in the PDF is used to move the view and the printed number to talk
// about it, and that the old position is not used after a move.
func TestLecturePointOutUsesDeckIndexAndInvalidatesLiveView(t *testing.T) {
	request := tutortest.Decode[api.ChatPipelineExecutionDTO](t, `{
		"chatMode":"LECTURE_CHAT", "course":{"id":7,"name":"Algorithms"},
		"user":{"id":1}, "settings":{"artemisBaseUrl":"https://artemis.invalid","selection":"LOCAL_AI"},
		"lecture":{"id":17,"title":"Recursion"}, "lectureUnitId":27,
		"context":[{"type":"combinedView","slides":{"type":"slides","page":2,"lectureUnitId":27},"video":{"type":"video","timestamp":50.5,"lectureUnitId":27}}]
	}`)
	retrieval := tutortest.Retrieval{Lectures: true}
	retrieval.OnContentAt = func(scope material.Scope, pages []material.SlidePosition, times []material.VideoPosition) material.LectureContent {
		if scope.CourseID != 7 || len(pages) != 1 || pages[0].Page != 2 || len(times) != 1 || times[0].Timestamp != 50.5 {
			t.Errorf("invalid viewing context: %+v %+v", pages, times)
		}
		return material.LectureContent{PageChunks: []material.Passage{{
			UUID: "current", LectureUnitID: 27, LectureUnitName: "Part 1", PageNumber: api.Ptr(2),
			DisplayPageNumber: api.Ptr(8), Text: "current slide text",
		}}}
	}
	retrieval.OnRetrieveLecture = func(_ context.Context, scope material.Scope, _ string, local bool) (material.LectureContent, error) {
		if api.Value(scope.LectureID) != 17 || api.Value(scope.LectureUnitID) != 27 || !local {
			t.Errorf("invalid lecture retrieval scope: %+v (local %v)", scope, local)
		}
		return material.LectureContent{
			PageChunks:     []material.Passage{{UUID: "target", LectureUnitID: 27, PageNumber: api.Ptr(9), DisplayPageNumber: api.Ptr(11), Text: "target slide text"}},
			Transcriptions: []material.Passage{{UUID: "recording", LectureUnitID: 27, SegmentStartTime: 53.0, SegmentEndTime: 54.0, Text: "transcript"}},
		}, nil
	}
	mainCalls := 0
	models := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if !modelRequest.Role.Local {
			t.Errorf("cloud model requested in local run: %+v", modelRequest.Role)
		}
		if modelRequest.Role.Pipeline != "chat_pipeline" {
			return tutortest.Reply(modelRequest, `{"decision":"keep","title":null}`), nil
		}
		mainCalls++
		messages := modeltext.JSON(modelRequest.Messages)
		switch mainCalls {
		case 1:
			tutortest.AssertContains(t, messages, "currently viewing page 8")
			if strings.Contains(messages, "current slide text") {
				t.Error("current position material leaked into system prompt")
			}
			return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "position", Name: "read_students_current_position"},
				llm.ToolCall{ID: "search", Name: "lecture_content_retrieval", Arguments: `{"query":"recursive base case"}`}), nil
		case 2:
			tutortest.AssertContains(t, messages, "current slide text")
			tutortest.AssertContains(t, messages, "Page: 11, point-out id: 9")
			return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "point", Name: "point_out_relevant_lecture_position", Arguments: `{"page":9,"timestamp":53.5}`},
				llm.ToolCall{ID: "position2", Name: "read_students_current_position"},
				llm.ToolCall{ID: "point2", Name: "point_out_relevant_lecture_position", Arguments: `{"page":9}`}), nil
		default:
			tutortest.AssertContains(t, messages, "You brought up the requested slide page and the video")
			tutortest.AssertContains(t, messages, "the position this tool described is no longer the one")
			tutortest.AssertContains(t, messages, "only one point-out per answer is allowed")
			return tutortest.Reply(modelRequest, "The example on page 11 shows where the method stops."), nil
		}
	}}
	reporter := &tutortest.Reporter{AcceptCommands: true}
	service := Service{Models: models, Retrieval: retrieval}
	if _, err := service.Answer(context.Background(), request, "", reporter); err != nil {
		t.Fatal(err)
	}
	if len(reporter.Commands) != 1 {
		t.Fatalf("commands = %v", reporter.Commands)
	}
	if got := modeltext.JSON(reporter.Commands[0]); got != `{"parameters":{"lectureUnitId":27,"page":9,"timestamp":53.5,"displayPage":11},"type":"pointOut"}` {
		t.Errorf("command wire JSON = %s", got)
	}
}

// TestChatSwitchToExerciseUsesTargetGuideWithoutDraft makes sure that a switch
// to a programming exercise has the same protection as a chat in the exercise:
// no draft is shown, and the review knows the right task.
func TestChatSwitchToExerciseUsesTargetGuideWithoutDraft(t *testing.T) {
	request := tutortest.Decode[api.ChatPipelineExecutionDTO](t, `{
		"chatMode":"COURSE_CHAT", "course":{"id":7,"name":"Algorithms","exercises":[{"id":8,"type":"programming","title":"Manage lists","problemStatement":"Refactor List<T>."}]},
		"user":{"id":1}, "settings":{"artemisBaseUrl":"https://artemis.invalid","selection":"LOCAL_AI","variant":"advanced","supportLevel":"low","streamResponse":true}
	}`)
	calls := 0
	models := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if !modelRequest.Role.Local {
			t.Errorf("cloud role %+v in local run", modelRequest.Role)
		}
		switch {
		case modelRequest.Role.Name == "guide":
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Refactor List<T>.")
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "spoiler detail")
			if modelRequest.OnDelta != nil || modelRequest.Role.Variant != "advanced" {
				t.Error("guide for a context switch should send only the final answer using the current variant")
			}
			return tutortest.Reply(modelRequest, "Try tracing the results for a list with one item."), nil
		case modelRequest.Role.Pipeline == "chat_pipeline":
			calls++
			if calls == 1 {
				return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "statement", Name: "get_exercise_problem_statement", Arguments: `{"exercise_id":8}`}), nil
			}
			if calls == 2 {
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "call "+string(rune(96))+"switch_chat_context")
				return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "switch", Name: "switch_chat_context", Arguments: `{"mode":"TEXT_EXERCISE_CHAT","entity_id":8}`},
					llm.ToolCall{ID: "old", Name: "get_submission_details"}), nil
			}
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Unavailable: this tool only has data")
			modelRequest.OnDelta("spoiler detail")
			return tutortest.Reply(modelRequest, "spoiler detail"), nil
		case modelRequest.Role.Pipeline == "session_title_generation_pipeline":
			return tutortest.Reply(modelRequest, `{"decision":"keep","title":null}`), nil
		case modelRequest.Role.Pipeline == "interaction_suggestion_pipeline":
			return tutortest.Reply(modelRequest, `{"questions":[]}`), nil
		default:
			return llm.ChatResult{}, fmt.Errorf("unexpected role %v", modelRequest.Role)
		}
	}}
	reporter := &tutortest.Reporter{}
	service := Service{Models: models, Retrieval: tutortest.Retrieval{}}
	if _, err := service.Answer(context.Background(), request, "", reporter); err != nil {
		t.Fatal(err)
	}
	if len(reporter.Drafts) != 0 {
		t.Fatalf("unreviewed exercise answer was streamed: %v", reporter.Drafts)
	}
	answer := reporter.Final()
	if answer["result"] != "Try tracing the results for a list with one item." {
		t.Errorf("bad final answer: %v", answer)
	}
	if got := modeltext.JSON(answer["suggestedContext"]); got != `{"mode":"PROGRAMMING_EXERCISE_CHAT","entityId":8}` {
		t.Errorf("bad context switch: %s", got)
	}
}

// TestChatGuideStreamsOnlyRevisedDraftAndBatchesUsage makes sure that only the
// reviewed text is streamed, and never the word for an accepted draft.
func TestChatGuideStreamsOnlyRevisedDraftAndBatchesUsage(t *testing.T) {
	cases := []struct {
		name      string
		guide     []string
		answer    string
		wantDraft string
	}{
		{name: "accepted with split sentinel", guide: []string{" !o", "k! "}, answer: "How is the current element chosen?"},
		{name: "rewritten", guide: []string{"Try ", "a single-element list."}, answer: "Try a single-element list.", wantDraft: "Try a single-element list."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := tutortest.Decode[api.ChatPipelineExecutionDTO](t, `{
				"chatMode":"PROGRAMMING_EXERCISE_CHAT", "course":{"id":7,"name":"Algorithms"},
				"user":{"id":1}, "settings":{"artemisBaseUrl":"https://artemis.invalid","streamResponse":true},
				"programmingExercise":{"id":9,"title":"Lists","problemStatement":"Review the update.","programmingLanguage":"JAVA"}
			}`)
			var guideCalled bool
			model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
				switch modelRequest.Role.Pipeline {
				case "chat_pipeline":
					if modelRequest.Role.Name == "guide" {
						if modelRequest.OnDelta == nil {
							t.Fatal("exercise guide did not request streaming")
						}
						guideCalled = true
						for _, delta := range tc.guide {
							modelRequest.OnDelta(delta)
						}
						return tutortest.Reply(modelRequest, strings.Join(tc.guide, "")), nil
					}
					if modelRequest.OnDelta != nil {
						t.Error("unreviewed exercise draft was requested as a stream")
					}
					tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "the build failed")
					return tutortest.Reply(modelRequest, "How is the current element chosen?"), nil
				case "session_title_generation_pipeline":
					return tutortest.Reply(modelRequest, `{"decision":"keep","title":null}`), nil
				default:
					return tutortest.Reply(modelRequest, `{"questions":[]}`), nil
				}
			}}
			reporter := &tutortest.Reporter{}
			service := Service{Models: model, Retrieval: tutortest.Retrieval{}}
			finalFields, err := service.Answer(context.Background(), request, "build_failed", reporter)
			if err != nil {
				t.Fatal(err)
			}
			if !guideCalled || reporter.Draft != tc.wantDraft || reporter.Final()["result"] != tc.answer {
				t.Errorf("guide called %v, draft %q, answer %v", guideCalled, reporter.Draft, reporter.Final()["result"])
			}
			tokens := finalFields["tokens"].([]llm.Usage)
			if len(tokens) != 4 || tokens[0].PipelineID != "IRIS_CHAT_EXERCISE_MESSAGE" || tokens[1].PipelineID != tokens[0].PipelineID {
				t.Errorf("wrong usage: %+v", tokens)
			}
		})
	}
}

// TestChatCompactsInParallelAndUsesLatestCoverage makes sure that the summary
// does not delay the answer, that it covers the right messages, and that a
// summary of another conversation is ignored.
func TestChatCompactsInParallelAndUsesLatestCoverage(t *testing.T) {
	var history []api.PyrisMessage
	messageText := "Walk through the recursive method and describe the base case clearly."
	for i := 1; i <= 14; i++ {
		role := api.USER
		if i%2 == 0 {
			role = api.LLM
		}
		history = append(history, tutortest.Decode[api.PyrisMessage](t, fmt.Sprintf(`{"id":%d,"sender":%q,"contents":[{"textContent":%q}]}`, i, role, messageText)))
	}
	history = append(history,
		tutortest.Decode[api.PyrisMessage](t, `{"sender":"SUMMARY","contents":[{"jsonContent":{"summary":"Valid earlier summary.","coversThroughMessageId":2}}]}`),
		tutortest.Decode[api.PyrisMessage](t, `{"sender":"SUMMARY","contents":[{"textContent":"{\"summary\":\"Invalid cross-session summary.\",\"coversThroughMessageId\":999}"}]}`),
	)
	request := api.ChatPipelineExecutionDTO{
		ChatMode: api.TEXTEXERCISECHAT, ChatHistory: &history, Course: api.CourseDTO{Id: 7},
		TextExercise: &api.TextExerciseDTO{Id: 42, Title: api.Ptr("Explain recursion")},
	}
	delivered := make(chan struct{})
	reporter := &tutortest.Reporter{OnUpdate: func(fields callback.Fields) bool {
		if fields["final"] == true {
			close(delivered)
		}
		return true
	}}
	model := tutortest.Models{
		Model: llm.Model{Type: "azure_chat", SupportsToolChoice: true, MaxInputTokens: 1000, CompactionThresholdTokens: 100},
		OnChat: func(ctx context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			messages := modeltext.JSON(modelRequest.Messages)
			switch modelRequest.PipelineID {
			case "IRIS_CHAT_COMPACTION":
				if modelRequest.ToolChoice != "none" || len(modelRequest.Tools) == 0 {
					t.Error("compaction must share the main prompt prefix, including disabled tools")
				}
				tutortest.AssertContains(t, messages, "Valid earlier summary.")
				tutortest.AssertContains(t, messages, "including your answer that starts with")
				select {
				case <-delivered:
				case <-ctx.Done():
					return llm.ChatResult{}, ctx.Err()
				}
				return tutortest.Reply(modelRequest, "<summary>A compact account of the prior steps.</summary>"), nil
			case "IRIS_SESSION_TITLE_GENERATION_PIPELINE":
				return tutortest.Reply(modelRequest, `{"decision":"keep","title":null}`), nil
			default:
				tutortest.AssertContains(t, messages, "Valid earlier summary.")
				if strings.Contains(messages, "Invalid cross-session summary.") {
					t.Error("used an invalid compaction boundary")
				}
				return tutortest.Reply(modelRequest, "Start with a trace that reaches the base case."), nil
			}
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	service := Service{Models: model, Retrieval: tutortest.Retrieval{}}
	fields, err := service.Answer(ctx, request, "", reporter)
	if err != nil {
		t.Fatal(err)
	}
	if summary := fields["compaction"].(*conversation.Summary); summary.CoversThroughMessageID != 6 || summary.Text != "A compact account of the prior steps." {
		t.Errorf("unexpected compaction %+v", summary)
	}
	if usage := fields["tokens"].([]llm.Usage); len(usage) != 3 || usage[2].PipelineID != "IRIS_CHAT_COMPACTION" {
		t.Errorf("compaction usage = %+v", usage)
	}
}

// TestChatFailureIncludesBillableRetriesAndCompletedActivity makes sure that a
// failed answer reports its cost and the calls of its tools.
func TestChatFailureIncludesBillableRetriesAndCompletedActivity(t *testing.T) {
	model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if strings.Contains(modeltext.JSON(modelRequest.Messages), "tool_call_id") {
			result := tutortest.Reply(modelRequest, "")
			result.Usage = append(result.Usage, result.Usage...)
			return result, llm.ErrIncomplete
		}
		return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "details", Name: "get_course_details"}), nil
	}}
	service := Service{Models: model, Retrieval: tutortest.Retrieval{}}
	reporter := &tutortest.Reporter{}
	fields, err := service.Answer(context.Background(), api.ChatPipelineExecutionDTO{ChatMode: api.COURSECHAT}, "", reporter)
	if !errors.Is(err, llm.ErrIncomplete) || reporter.Final() != nil {
		t.Fatalf("bad failure err=%v final=%v", err, reporter.Final())
	}
	if got := len(fields["tokens"].([]llm.Usage)); got != 3 {
		t.Errorf("%d billable calls, want 3", got)
	}
	if activities := fields["activities"].([]agent.Activity); len(activities) != 1 || activities[0].State != "FINISHED" {
		t.Errorf("unexpected terminal activities: %+v", activities)
	}
}

// TestChatDoesNotCiteToolContentCutByBudget makes sure that a source is not
// cited if the model could read only a part of it.
func TestChatDoesNotCiteToolContentCutByBudget(t *testing.T) {
	model := tutortest.Models{
		Model: llm.Model{MaxInputTokens: 700},
		OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			if modelRequest.Role.Pipeline == "citation_pipeline" {
				t.Error("called the labeling model for a source the agent did not read")
			}
			if modelRequest.Role.Pipeline == "session_title_generation_pipeline" {
				return tutortest.Reply(modelRequest, `{"decision":"keep","title":null}`), nil
			}
			if strings.Contains(modeltext.JSON(modelRequest.Messages), "tool_call_id") {
				tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Output shortened")
				return tutortest.Reply(modelRequest, "Here is a general explanation. [src:1]"), nil
			}
			return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "retrieve", Name: "lecture_content_retrieval", Arguments: `{"query":"recursion"}`}), nil
		},
	}
	retrieval := tutortest.Retrieval{Lectures: true, OnRetrieveLecture: func(_ context.Context, _ material.Scope, _ string, _ bool) (material.LectureContent, error) {
		return material.LectureContent{PageChunks: []material.Passage{{
			UUID: "source", LectureUnitID: 1, PageNumber: api.Ptr(1), Text: strings.Repeat("A full body of material. ", 25),
		}}}, nil
	}}
	service := Service{Models: model, Retrieval: retrieval}
	reporter := &tutortest.Reporter{}
	if _, err := service.Answer(context.Background(), api.ChatPipelineExecutionDTO{ChatMode: api.LECTURECHAT}, "", reporter); err != nil {
		t.Fatal(err)
	}
	if got := reporter.Final()["result"]; got != "Here is a general explanation." {
		t.Errorf("truncated source reached answer: %q", got)
	}
}

// TestLectureRetrievalSearchLimitResetsWhenChangingContext makes sure that the
// model can search again after a switch and cannot use the results from before
// it.
func TestLectureRetrievalSearchLimitResetsWhenChangingContext(t *testing.T) {
	calls := 0
	retrieval := tutortest.Retrieval{Lectures: true, OnRetrieveLecture: func(_ context.Context, scope material.Scope, _ string, _ bool) (material.LectureContent, error) {
		calls++
		if calls <= 3 && api.Value(scope.LectureID) != 8 || calls >= 4 && api.Value(scope.LectureID) != 9 {
			t.Errorf("retrieval call %d resolved old lecture: %+v", calls, scope)
		}
		return material.LectureContent{PageChunks: []material.Passage{{UUID: fmt.Sprint(calls)}}}, nil
	}}
	clients := agent.Clients{Retrieval: retrieval}
	run := chatRun{Run: agent.Run{Clients: &clients}, request: api.ChatPipelineExecutionDTO{
		ChatMode: api.LECTURECHAT, Lecture: &api.PyrisLectureDTO{Id: 8},
		Course: api.CourseDTO{Id: 7, Lectures: &[]api.PyrisLectureDTO{{Id: 8}, {Id: 9}}},
	}}
	run.material = materialtools.SearchTools{Run: &run.Run, Scope: run.lectureScope, HasLectures: true}
	lecture := run.material.LectureSearch()
	ctx := context.Background()
	for i := 1; i <= 4; i++ {
		got, err := lecture.Invoke(ctx, agent.Arguments{"query": "recursion"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 4 {
			tutortest.AssertContains(t, got.(string), "already searched 3 times")
		}
	}
	if got, err := run.contextSwitchTool().Invoke(ctx, agent.Arguments{"mode": "LECTURE_CHAT", "entity_id": 9}); err != nil {
		t.Fatal(err)
	} else {
		tutortest.AssertContains(t, got.(string), "Successfully registered")
	}
	if got, err := lecture.Invoke(ctx, agent.Arguments{"query": "recursion"}); err != nil || strings.Contains(got.(string), "already searched") {
		t.Errorf("switch did not reset the search budget: %q, %v", got, err)
	}
	if calls != 4 || len(run.material.Found.PageChunks) != 1 || run.material.Found.PageChunks[0].UUID != "4" {
		t.Errorf("new scope has stale content: calls %d, chunks %+v", calls, run.material.Found.PageChunks)
	}
}

// TestChatCancellationDoesNotInvokeTools makes sure that a canceled run stops
// before the next tool.
func TestChatCancellationDoesNotInvokeTools(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		cancel()
		return tutortest.Reply(modelRequest, "", llm.ToolCall{ID: "course", Name: "get_course_details"}), nil
	}}
	service := Service{Models: model, Retrieval: tutortest.Retrieval{}}
	reporter := &tutortest.Reporter{}
	fields, err := service.Answer(ctx, api.ChatPipelineExecutionDTO{ChatMode: api.COURSECHAT}, "", reporter)
	if !errors.Is(err, context.Canceled) || len(reporter.Frames) != 0 || len(fields["tokens"].([]llm.Usage)) != 1 {
		t.Errorf("canceled fields %+v, activity count %d, error %v", fields, len(reporter.Frames), err)
	}
}

// TestQuizGeneratesParallelGroundedQuestionsAndMergesLaterCall protects a quiz
// from the material of the lecture, two calls in one answer, the limit of ten
// questions, and the form in which Artemis finds the quiz.
func TestQuizGeneratesParallelGroundedQuestionsAndMergesLaterCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var materialCalls int
	retrieval := tutortest.Retrieval{Lectures: true, OnQuizMaterial: func(scope material.Scope) string {
		materialCalls++
		if scope.LectureID == nil || *scope.LectureID != 6 || scope.LectureUnitID != nil {
			t.Errorf("incorrect quiz grounding scope: %+v", scope)
		}
		return "Lecture: Lists, Unit: Recursion, Page 7\nGrounded content."
	}}
	firstStarted, secondStarted := make(chan struct{}), make(chan struct{})
	model := tutortest.Models{OnChat: func(ctx context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		prompt := modeltext.JSON(modelRequest.Messages)
		tutortest.AssertContains(t, prompt, "Grounded content")
		if !modelRequest.Role.Local || modelRequest.Role.Pipeline != "mcq_generation_pipeline" || modelRequest.PipelineID != "IRIS_MCQ_GENERATION_PIPELINE" {
			t.Errorf("bad quiz model: %+v", modelRequest.Role)
		}
		switch {
		case strings.Contains(prompt, "teaching assistant preparing quiz questions"):
			return tutortest.Reply(modelRequest, `Topics [1,2]: ["base case","recursive call"]`), nil
		case strings.Contains(prompt, "about: base case"):
			close(firstStarted)
			select {
			case <-secondStarted:
			case <-ctx.Done():
				return llm.ChatResult{}, ctx.Err()
			}
		case strings.Contains(prompt, "about: recursive call"):
			close(secondStarted)
			select {
			case <-firstStarted:
			case <-ctx.Done():
				return llm.ChatResult{}, ctx.Err()
			}
		}
		return tutortest.Reply(modelRequest, `Here is question [1]:
{"type":"mcq","question":"Base case? [src:3]","options":[{"text":"Stop","correct":true},{"text":"Continue"},{"text":"Restart"},{"text":"Skip"}],"explanation":"A stop condition.","source":"Recursion"}
Trailing text.`), nil
	}}
	reporter := &tutortest.Reporter{}
	clients := agent.Clients{Models: model, Retrieval: retrieval}
	run := chatRun{
		Run: agent.Run{Clients: &clients, Reporter: reporter, Settings: api.PipelineExecutionSettingsDTO{Selection: api.Ptr("LOCAL_AI")}},
		request: api.ChatPipelineExecutionDTO{
			ChatMode: api.LECTURECHAT, Course: api.CourseDTO{Id: 7}, Lecture: &api.PyrisLectureDTO{Id: 6}, LectureUnitId: api.Ptr(8),
		},
	}
	run.material.HasLectures = true
	if _, err := run.generateQuiz(ctx, nil, "Generate two questions", 2); err != nil {
		t.Fatal(err)
	}
	if result, err := run.generateQuiz(ctx, nil, "More", 1); err != nil || result != quiz.Placeholder {
		t.Errorf("quiz tool returned %q, %v", result, err)
	}
	if len(run.quizQuestions) != 3 || len(run.Usage) != 4 || materialCalls != 2 {
		t.Errorf("generated %d questions, billed %d calls, fetched material %d times", len(run.quizQuestions), len(run.Usage), materialCalls)
	}
	widget := quiz.Insert("Try these. "+quiz.Placeholder+quiz.Placeholder, run.quizQuestions, run.isQuizSet)
	// Artemis finds a quiz inside an answer with this expression. Another first
	// key splits the quiz into raw JSON text and single questions.
	embedded := regexp.MustCompile(`\{\s*"type"\s*:\s*"mcq(?:-set)?"\s*,`)
	if match := embedded.FindStringIndex(widget); match == nil || !strings.HasPrefix(widget[match[0]:], `{"type":"mcq-set","questions":[{"type":"mcq",`) {
		t.Errorf("Artemis cannot find the quiz in %q", widget)
	}
	tutortest.AssertContains(t, widget, `"correct":false`)
	if strings.Contains(widget, "[src:") || strings.Contains(widget, `"source":`) || strings.Contains(widget, quiz.Placeholder) {
		t.Errorf("internal marker in final quiz %q", widget)
	}
	for i := len(run.quizQuestions); i < quiz.MaxQuestions; i++ {
		run.quizQuestions = append(run.quizQuestions, run.quizQuestions[0])
	}
	if result, err := run.generateQuiz(ctx, nil, "More", 1); err != nil || !strings.Contains(result, "already has 10 questions") || materialCalls != 2 {
		t.Errorf("quiz did not enforce per-answer limit: %q, error %v, material calls %d", result, err, materialCalls)
	}
}
