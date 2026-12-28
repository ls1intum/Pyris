package tutor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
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
	material := fakeMaterial{faq: func(scope material.Scope, query string, limit int, alpha float64, local bool) []material.FAQ {
		if scope.BaseURL != "https://artemis.invalid" || scope.CourseID != 3 || query != "The exam is on Tuesday." || limit != 10 || alpha != 0.75 || !local {
			t.Errorf("bad FAQ lookup scope=%+v query=%s limit=%d alpha=%f local=%v", scope, query, limit, alpha, local)
		}
		return []material.FAQ{{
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
		service := Service{models: model, retrieval: fakeMaterial{faq: func(material.Scope, string, int, float64, bool) []material.FAQ {
			return []material.FAQ{{FAQID: 9, CourseID: 3}}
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
