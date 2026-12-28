package authoring

// This file tests the pipelines with prepared answers of a model.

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
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/tutortest"
)

// TestFAQRewriteRetrievesCourseMaterialAndBillsConsistency protects the
// comparison of a rewritten FAQ: the search, the choice of the local model, the
// fields for Artemis, and the cost of both requests.
func TestFAQRewriteRetrievesCourseMaterialAndBillsConsistency(t *testing.T) {
	model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if modelRequest.Role.Variant != "faq" || !modelRequest.Role.Local || modelRequest.PipelineID != rewritingBilling {
			t.Errorf("unexpected model request: %+v", modelRequest.Role)
		}
		switch modelRequest.Role.Name {
		case "rewriting":
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "The exam is on Tuseday.")
			return tutortest.Reply(modelRequest, "```markdown\nThe exam is on Tuesday.\n```"), nil
		case "consistency":
			tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "The exam is on Wednesday.")
			return tutortest.Reply(modelRequest, "```json\n"+`{
				"type":"inconsistent","faqs":[{"faq_id":9,"faq_question_title":"When is the exam?","faq_question_answer":"The exam is on Wednesday."}],
				"improved version":"The exam is on Wednesday.","suggestion":["Use Wednesday as the exam day."]
			}`+"\n```"), nil
		default:
			return llm.ChatResult{}, fmt.Errorf("unexpected role %v", modelRequest.Role)
		}
	}}
	retrieval := tutortest.Retrieval{OnRetrieveFAQs: func(scope material.Scope, query string, limit int, alpha float64, local bool) []material.FAQ {
		if scope.BaseURL != "https://artemis.invalid" || scope.CourseID != 3 || query != "The exam is on Tuesday." || limit != 10 || alpha != 0.75 || !local {
			t.Errorf("bad FAQ lookup scope=%+v query=%s limit=%d alpha=%f local=%v", scope, query, limit, alpha, local)
		}
		return []material.FAQ{{
			FAQID: 9, QuestionTitle: "When is the exam?", QuestionAnswer: "The exam is on Wednesday.",
			CourseID: 3, BaseURL: scope.BaseURL,
		}}
	}}
	request := tutortest.Decode[api.RewritingPipelineExecutionDTO](t, `{
		"execution":{"settings":{"artemisBaseUrl":"https://artemis.invalid","variant":"faq","selection":"LOCAL_AI"}},
		"courseId":3,"toBeRewritten":"The exam is on Tuseday."
	}`)
	service := Service{Models: model, Retrieval: retrieval}
	fields, err := service.Rewrite(context.Background(), request, &tutortest.Reporter{})
	if err != nil {
		t.Fatal(err)
	}
	if fields["result"] != "The exam is on Tuesday." || fields["improvement"] != "The exam is on Wednesday." {
		t.Errorf("bad rewrite: %+v", fields)
	}
	if got := modeltext.JSON(fields["inconsistencies"]); got != `["FAQ ID: 9, Title: When is the exam?, Answer: The exam is on Wednesday."]` {
		t.Errorf("unexpected inconsistencies: %s", got)
	}
	if len(fields["tokens"].([]llm.Usage)) != 2 {
		t.Errorf("expected both model costs in %+v", fields["tokens"])
	}
}

// TestConsistentFAQIgnoresUnusedFields makes sure that an FAQ without a
// conflict succeeds, whatever the model writes into the fields for conflicts.
func TestConsistentFAQIgnoresUnusedFields(t *testing.T) {
	for _, check := range []string{
		`{"type":"consistent","suggestion":"","faqs":"none","improved version":null}`,
		"```json\n{\"type\":\"consistent\",\"message\":\"ok\"}",
	} {
		model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			if modelRequest.Role.Name == "consistency" {
				return tutortest.Reply(modelRequest, check), nil
			}
			return tutortest.Reply(modelRequest, "Rewritten."), nil
		}}
		service := Service{Models: model, Retrieval: tutortest.Retrieval{OnRetrieveFAQs: func(material.Scope, string, int, float64, bool) []material.FAQ {
			return []material.FAQ{{FAQID: 9, CourseID: 3}}
		}}}
		request := tutortest.Decode[api.RewritingPipelineExecutionDTO](t, `{"execution":{"settings":{"variant":"faq"}},"courseId":3,"toBeRewritten":"Text"}`)
		fields, err := service.Rewrite(t.Context(), request, &tutortest.Reporter{})
		if err != nil || fields["result"] != "Rewritten." || modeltext.JSON(fields["inconsistencies"]) != "[]" {
			t.Errorf("%s: %v, %v", check, fields, err)
		}
	}
}

// TestProblemStatementRewriteMaintainsMarkdown makes sure that the syntax for
// tasks and characters such as < stay as they are.
func TestProblemStatementRewriteMaintainsMarkdown(t *testing.T) {
	model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if modelRequest.Role.Name != "rewriting" || modelRequest.Role.Variant != "problem_statement" {
			t.Errorf("incorrect rewrite model %+v", modelRequest.Role)
		}
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "List<T>")
		return tutortest.Reply(modelRequest, "```markdown\n[task][Sort a list](sortList)\n```"), nil
	}}
	service := Service{Models: model}
	request := api.RewritingPipelineExecutionDTO{ToBeRewritten: "Sort a List<T>", Execution: api.PipelineExecutionDTO{
		Settings: api.PipelineExecutionSettingsDTO{Variant: api.Ptr("problem_statement")},
	}}
	fields, err := service.Rewrite(context.Background(), request, &tutortest.Reporter{})
	if err != nil || fields["result"] != "[task][Sort a list](sortList)" {
		t.Errorf("rewrite fields %+v, error %v", fields, err)
	}
}

// TestCompetencyExtractionKeepsValidObjectsAfterProse protects the reading of
// competencies between other text, and the limit for their number.
func TestCompetencyExtractionKeepsValidObjectsAfterProse(t *testing.T) {
	model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "Do not repeat these competencies.")
		tutortest.AssertContains(t, modeltext.JSON(modelRequest.Messages), "APPLY, ANALYZE")
		return tutortest.Reply(modelRequest, `You could use these competencies:
{"title":"Another taxonomy","description":"Understand code.","taxonomy":"REMEMBER"}
{"title":"A title has over four words","description":"Describe the task.","taxonomy":"ANALYZE"}
{"title":"Analyze loops","description":"- Trace a for-loop {i}.","taxonomy":"ANALYZE"}
{"title":"Apply recursion","description":"- Implement a base case.","taxonomy":"APPLY"}
{"title":"Additional skill","description":"- Exceed the cap.","taxonomy":"APPLY"}`), nil
	}}
	service := Service{Models: model}
	request := tutortest.Decode[api.CompetencyExtractionPipelineExecutionDTO](t, `{
		"execution":{"settings":{}},"courseDescription":"Algorithm design","maxN":4,"taxonomyOptions":["APPLY","ANALYZE"],
		"currentCompetencies":[{"title":"Lists","description":"- Implement an array.","taxonomy":"APPLY"}]
	}`)
	fields, err := service.ExtractCompetencies(context.Background(), request, &tutortest.Reporter{})
	if err != nil {
		t.Fatal(err)
	}
	got := fields["result"].([]api.Competency)
	if len(got) != 4 || got[0].Title != "Another taxonomy" || got[1].Title != "A title has over four words" || got[3].Title != "Apply recursion" || !strings.Contains(got[2].Description, "{i}") {
		t.Errorf("wrong competencies: %+v", got)
	}
}

// TestInconsistencyReviewsEachUnionPathAndBillsPartialFailures makes sure that
// a file is checked even if it exists only in the template or only in the
// solution, that the order is always the same, and that a failure still reports
// all cost.
func TestInconsistencyReviewsEachUnionPathAndBillsPartialFailures(t *testing.T) {
	request := tutortest.Decode[api.InconsistencyCheckPipelineExecutionDTO](t, `{
		"execution":{"settings":{}}, "exercise":{"id":8,"problemStatement":"Sort a list",
			"templateRepository":{"one":"template","both":"starter"},
			"solutionRepository":{"two":"solution","both":"completed"}}
	}`)
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprint("solver failure=", failure), func(t *testing.T) {
			var calls atomic.Int32
			var summarize atomic.Bool
			model := tutortest.Models{OnChat: func(_ context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
				prompt := modeltext.JSON(modelRequest.Messages)
				if modelRequest.Role.Name == "prettify" {
					summarize.Store(true)
					tutortest.AssertContains(t, prompt, "PotentialFileIssues")
					if firstIndex, secondIndex := strings.Index(prompt, "filePath="+string(rune(96))+"both"), strings.Index(prompt, "filePath="+string(rune(96))+"two"); firstIndex < 0 || secondIndex <= firstIndex {
						t.Errorf("unstable solver ordering: %q", prompt)
					}
					return tutortest.Reply(modelRequest, "# Summary of Consistency Issues\n- Check the empty list."), nil
				}
				calls.Add(1)
				if strings.Contains(prompt, "path='one'") {
					tutortest.AssertContains(t, prompt, "no file found")
					if failure {
						return tutortest.Reply(modelRequest, ""), llm.ErrIncomplete
					}
				}
				return tutortest.Reply(modelRequest, "Check the empty list."), nil
			}}
			reporter := &tutortest.Reporter{}
			service := Service{Models: model}
			fields, err := service.FindInconsistencies(context.Background(), request, reporter)
			if calls.Load() != 3 || summarize.Load() == failure {
				t.Errorf("solver calls %d, summary %v, failure %v", calls.Load(), summarize.Load(), failure)
			}
			if len(reporter.Updates) != 1 {
				t.Errorf("expected one initial update: %v", reporter.Updates)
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

// TestCompetenciesFromLooseJSON protects the reading of objects that are not
// quite valid.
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
