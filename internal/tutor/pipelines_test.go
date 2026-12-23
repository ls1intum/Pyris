package tutor

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

func TestFAQRewriteRetrievesCourseMaterialAndBillsConsistency(t *testing.T) {
	model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		if req.Role.Variant != "faq" || !req.Role.Local || req.PipelineID != rewritingBilling {
			t.Errorf("unexpected model request: %+v", req.Role)
		}
		switch req.Role.Name {
		case "rewriting":
			assertContains(t, jsonText(req.Messages), "The exam is on Tuseday.")
			return reply(req, "```markdown\nThe exam is on Tuesday.\n```"), nil
		case "consistency":
			assertContains(t, jsonText(req.Messages), "The exam is on Wednesday.")
			return reply(req, "```json\n"+`{
				"type":"inconsistent","faqs":[{"faq_id":9,"faq_question_title":"When is the exam?","faq_question_answer":"The exam is on Wednesday."}],
				"improved version":"The exam is on Wednesday.","suggestion":["Use Wednesday as the exam day."]
			}`+"\n```"), nil
		default:
			return llm.ChatResult{}, fmt.Errorf("unexpected role %v", req.Role)
		}
	}}
	material := fakeMaterial{faq: func(scope search.Scope, query string, limit int, alpha float64, local bool) []search.FAQ {
		if scope.BaseURL != "https://artemis.invalid" || scope.CourseID != 3 || query != "The exam is on Tuesday." || limit != 10 || alpha != 0.75 || !local {
			t.Errorf("bad FAQ lookup scope=%+v query=%s limit=%d alpha=%f local=%v", scope, query, limit, alpha, local)
		}
		return []search.FAQ{{
			FAQID: 9, QuestionTitle: "When is the exam?", QuestionAnswer: "The exam is on Wednesday.",
			CourseID: 3, BaseURL: scope.BaseURL,
		}}
	}}
	dto := apiJSON[api.RewritingPipelineExecutionDTO](t, `{
		"execution":{"settings":{"artemisBaseUrl":"https://artemis.invalid","variant":"faq","selection":"LOCAL_AI"}},
		"courseId":3,"toBeRewritten":"The exam is on Tuseday."
	}`)
	service := Service{models: model, retrieval: material}
	fields, err := service.Rewrite(context.Background(), dto, &recordingReporter{})
	if err != nil {
		t.Fatal(err)
	}
	if fields["result"] != "The exam is on Tuesday." || fields["improvement"] != "The exam is on Wednesday." {
		t.Errorf("bad rewrite: %+v", fields)
	}
	if got := jsonText(fields["inconsistencies"]); got != `["FAQ ID: 9, Title: When is the exam?, Answer: The exam is on Wednesday."]` {
		t.Errorf("unexpected inconsistencies: %s", got)
	}
	if len(fields["tokens"].([]llm.Usage)) != 2 {
		t.Errorf("expected both model costs in %+v", fields["tokens"])
	}
}

func TestConsistentFAQIgnoresUnusedFields(t *testing.T) {
	for _, check := range []string{
		`{"type":"consistent","suggestion":"","faqs":"none","improved version":null}`,
		"```json\n{\"type\":\"consistent\",\"message\":\"ok\"}",
	} {
		model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
			if req.Role.Name == "consistency" {
				return reply(req, check), nil
			}
			return reply(req, "Rewritten."), nil
		}}
		service := Service{models: model, retrieval: fakeMaterial{faq: func(search.Scope, string, int, float64, bool) []search.FAQ {
			return []search.FAQ{{FAQID: 9, CourseID: 3}}
		}}}
		dto := apiJSON[api.RewritingPipelineExecutionDTO](t, `{"execution":{"settings":{"variant":"faq"}},"courseId":3,"toBeRewritten":"Text"}`)
		fields, err := service.Rewrite(t.Context(), dto, &recordingReporter{})
		if err != nil || fields["result"] != "Rewritten." || jsonText(fields["inconsistencies"]) != "[]" {
			t.Errorf("%s: %v, %v", check, fields, err)
		}
	}
}

func TestProblemStatementRewriteMaintainsMarkdown(t *testing.T) {
	model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		if req.Role.Name != "rewriting" || req.Role.Variant != "problem_statement" {
			t.Errorf("incorrect rewrite model %+v", req.Role)
		}
		assertContains(t, jsonText(req.Messages), "List<T>")
		return reply(req, "```markdown\n[task][Sort a list](sortList)\n```"), nil
	}}
	service := Service{models: model}
	dto := api.RewritingPipelineExecutionDTO{ToBeRewritten: "Sort a List<T>", Execution: api.PipelineExecutionDTO{
		Settings: api.PipelineExecutionSettingsDTO{Variant: api.Ptr("problem_statement")},
	}}
	fields, err := service.Rewrite(context.Background(), dto, &recordingReporter{})
	if err != nil || fields["result"] != "[task][Sort a list](sortList)" {
		t.Errorf("rewrite fields %+v, error %v", fields, err)
	}
}

func TestCompetencyExtractionKeepsValidObjectsAfterProse(t *testing.T) {
	model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		assertContains(t, jsonText(req.Messages), "Do not repeat these competencies.")
		assertContains(t, jsonText(req.Messages), "APPLY, ANALYZE")
		return reply(req, `You could use these competencies:
{"title":"Another taxonomy","description":"Understand code.","taxonomy":"REMEMBER"}
{"title":"A title has over four words","description":"Describe the task.","taxonomy":"ANALYZE"}
{"title":"Analyze loops","description":"- Trace a for-loop {i}.","taxonomy":"ANALYZE"}
{"title":"Apply recursion","description":"- Implement a base case.","taxonomy":"APPLY"}
{"title":"Additional skill","description":"- Exceed the cap.","taxonomy":"APPLY"}`), nil
	}}
	service := Service{models: model}
	dto := apiJSON[api.CompetencyExtractionPipelineExecutionDTO](t, `{
		"execution":{"settings":{}},"courseDescription":"Algorithm design","maxN":4,"taxonomyOptions":["APPLY","ANALYZE"],
		"currentCompetencies":[{"title":"Lists","description":"- Implement an array.","taxonomy":"APPLY"}]
	}`)
	fields, err := service.Competencies(context.Background(), dto, &recordingReporter{})
	if err != nil {
		t.Fatal(err)
	}
	got := fields["result"].([]api.Competency)
	if len(got) != 4 || got[0].Title != "Another taxonomy" || got[1].Title != "A title has over four words" || got[3].Title != "Apply recursion" || !strings.Contains(got[2].Description, "{i}") {
		t.Errorf("wrong competencies: %+v", got)
	}
}

func TestInconsistencyReviewsEachUnionPathAndBillsPartialFailures(t *testing.T) {
	dto := apiJSON[api.InconsistencyCheckPipelineExecutionDTO](t, `{
		"execution":{"settings":{}}, "exercise":{"id":8,"problemStatement":"Sort a list",
			"templateRepository":{"one":"template","both":"starter"},
			"solutionRepository":{"two":"solution","both":"completed"}}
	}`)
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprint("solver failure=", failure), func(t *testing.T) {
			var calls atomic.Int32
			var summarize atomic.Bool
			model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
				prompt := jsonText(req.Messages)
				if req.Role.Name == "prettify" {
					summarize.Store(true)
					assertContains(t, prompt, "PotentialFileIssues")
					if stringIndex, two := strings.Index(prompt, "filePath="+string(rune(96))+"both"), strings.Index(prompt, "filePath="+string(rune(96))+"two"); stringIndex < 0 || two <= stringIndex {
						t.Errorf("unstable solver ordering: %q", prompt)
					}
					return reply(req, "# Summary of Consistency Issues\n- Check the empty list."), nil
				}
				calls.Add(1)
				if strings.Contains(prompt, "path='one'") {
					assertContains(t, prompt, "no file found")
					if failure {
						return reply(req, ""), llm.ErrIncomplete
					}
				}
				return reply(req, "Check the empty list."), nil
			}}
			reporter := &recordingReporter{}
			service := Service{models: model}
			fields, err := service.Inconsistency(context.Background(), dto, reporter)
			if calls.Load() != 3 || summarize.Load() == failure {
				t.Errorf("solver calls %d, summary %v, failure %v", calls.Load(), summarize.Load(), failure)
			}
			if len(reporter.updates) != 1 {
				t.Errorf("expected one initial update: %v", reporter.updates)
			}
			if failure {
				if !errors.Is(err, llm.ErrIncomplete) || len(fields["tokens"].([]llm.Usage)) != 3 {
					t.Errorf("bad failure usage: %+v, error %v", fields, err)
				}
			} else if err != nil || fields["result"] != "- Check the empty list." || len(fields["tokens"].([]llm.Usage)) != 4 {
				t.Errorf("bad summary result: %+v, error %v", fields, err)
			}
		})
	}
}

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

func TestAgentForceAnswerAndToolValidation(t *testing.T) {
	tests := []struct{ supportsChoice bool }{{true}, {false}}
	for _, tc := range tests {
		t.Run(fmt.Sprint("tool_choice=", tc.supportsChoice), func(t *testing.T) {
			var calls, invoked int
			model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
				calls++
				switch calls {
				case 1:
					return reply(req, "", llm.ToolCall{ID: "invalid", Name: "available", Arguments: `{"surprise":"invalid"}`},
						llm.ToolCall{ID: "unknown", Name: "virtual", Arguments: `{}`}), nil
				case 2:
					text := jsonText(req.Messages)
					assertContains(t, text, "unknown argument(s) for available: surprise")
					assertContains(t, text, "There is no tool named 'virtual'.")
					fallthrough
				default:
					if calls > 15 {
						if tc.supportsChoice && (req.ToolChoice != "none" || len(req.Tools) == 0) {
							t.Errorf("forced reply missing disabled tools: %+v", req)
						}
						if !tc.supportsChoice && (len(req.Tools) != 0 || !strings.Contains(jsonText(req.Messages), finalAnswerInstruction)) {
							t.Error("forced reply must omit tools when the upstream model ignores tool_choice")
						}
						return reply(req, "Final answer"), nil
					}
					return reply(req, "", llm.ToolCall{ID: fmt.Sprint(calls), Name: "available", Arguments: `{"count":"1"}`}), nil
				}
			}}
			reporter := &recordingReporter{}
			service := Service{models: model}
			r := run{svc: &service, reporter: reporter}
			tools := []tool{{
				name: "available", parameters: []toolParameter{{name: "count", kind: "integer"}},
				invoke: func(_ context.Context, args toolArguments) (any, error) {
					invoked += args.integer("count")
					return "work", nil
				},
			}}
			result, err := r.agent(context.Background(), agentOptions{
				request: llm.ChatRequest{Messages: []llm.Message{textMessage("user", "Can you help me?")}},
				model:   llm.Model{SupportsToolChoice: tc.supportsChoice}, tools: tools, activity: &activityTracker{reporter: reporter},
			})
			if err != nil || result.final.Text != "Final answer" || calls != 16 || invoked != 14 || len(r.usage) != 16 {
				t.Errorf("agent result %v, calls %d, invoked %d, usage %d, err %v", result.final.Text, calls, invoked, len(r.usage), err)
			}
			if steps := reporter.progress[1]["activities"].([]activity); len(steps) != 1 || steps[0].State != "FAILED" {
				t.Errorf("bad activity for invalid call %+v", steps)
			}
		})
	}
}

func TestChatCancellationDoesNotInvokeTools(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		cancel()
		return reply(req, "", llm.ToolCall{ID: "course", Name: "get_course_details"}), nil
	}}
	service := Service{models: model, retrieval: fakeMaterial{}}
	reporter := &recordingReporter{}
	fields, err := service.Chat(ctx, api.ChatPipelineExecutionDTO{ChatMode: api.COURSECHAT}, "", reporter)
	if !errors.Is(err, context.Canceled) || len(reporter.progress) != 0 || len(fields["tokens"].([]llm.Usage)) != 1 {
		t.Errorf("canceled fields %+v, activity count %d, error %v", fields, len(reporter.progress), err)
	}
}

func TestQuizGeneratesParallelGroundedQuestionsAndMergesLaterCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var materialCalls int
	retrieval := fakeMaterial{lectures: true, quiz: func(scope search.Scope) string {
		materialCalls++
		if scope.LectureID == nil || *scope.LectureID != 6 || scope.LectureUnitID != nil {
			t.Errorf("incorrect quiz grounding scope: %+v", scope)
		}
		return "Lecture: Lists, Unit: Recursion, Page 7\nGrounded content."
	}}
	firstStarted, secondStarted := make(chan struct{}), make(chan struct{})
	model := scriptedModels{answer: func(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		prompt := jsonText(req.Messages)
		assertContains(t, prompt, "Grounded content")
		if !req.Role.Local || req.Role.Pipeline != "mcq_generation_pipeline" || req.PipelineID != "IRIS_MCQ_GENERATION_PIPELINE" {
			t.Errorf("bad quiz model: %+v", req.Role)
		}
		switch {
		case strings.Contains(prompt, "teaching assistant preparing quiz questions"):
			return reply(req, `Topics [1,2]: ["base case","recursive call"]`), nil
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
		return reply(req, `Here is question [1]:
{"type":"mcq","question":"Base case? [src:3]","options":[{"text":"Stop","correct":true},{"text":"Continue"},{"text":"Restart"},{"text":"Skip"}],"explanation":"A stop condition.","source":"Recursion"}
Trailing text.`), nil
	}}
	reporter := &recordingReporter{}
	service := Service{models: model, retrieval: retrieval}
	c := chatRun{
		run: run{svc: &service, reporter: reporter, settings: api.PipelineExecutionSettingsDTO{Selection: api.Ptr("LOCAL_AI")}},
		dto: api.ChatPipelineExecutionDTO{
			ChatMode: api.LECTURECHAT, Course: api.CourseDTO{Id: 7}, Lecture: &api.PyrisLectureDTO{Id: 6}, LectureUnitId: api.Ptr(8),
		},
	}
	c.material.allowLecture = true
	if _, err := c.generateQuiz(ctx, nil, "Generate two questions", 2); err != nil {
		t.Fatal(err)
	}
	if result, err := c.generateQuiz(ctx, nil, "More", 1); err != nil || result != quizPlaceholder {
		t.Errorf("quiz tool returned %q, %v", result, err)
	}
	if len(c.quiz) != 3 || len(c.usage) != 4 || materialCalls != 2 {
		t.Errorf("generated %d questions, billed %d calls, fetched material %d times", len(c.quiz), len(c.usage), materialCalls)
	}
	quiz := insertQuiz("Try these. "+quizPlaceholder+quizPlaceholder, c.quiz, c.quizSet)
	// Artemis finds a quiz inside an answer with this expression. Another first
	// key splits the quiz into raw JSON text and single questions.
	embedded := regexp.MustCompile(`\{\s*"type"\s*:\s*"mcq(?:-set)?"\s*,`)
	if at := embedded.FindStringIndex(quiz); at == nil || !strings.HasPrefix(quiz[at[0]:], `{"type":"mcq-set","questions":[{"type":"mcq",`) {
		t.Errorf("Artemis cannot find the quiz in %q", quiz)
	}
	assertContains(t, quiz, `"correct":false`)
	if strings.Contains(quiz, "[src:") || strings.Contains(quiz, `"source":`) || strings.Contains(quiz, quizPlaceholder) {
		t.Errorf("internal marker in final quiz %q", quiz)
	}
	for i := len(c.quiz); i < maxQuizQuestions; i++ {
		c.quiz = append(c.quiz, c.quiz[0])
	}
	if result, err := c.generateQuiz(ctx, nil, "More", 1); err != nil || !strings.Contains(result, "already has 10 questions") || materialCalls != 2 {
		t.Errorf("quiz did not enforce per-answer limit: %q, error %v, material calls %d", result, err, materialCalls)
	}
}
