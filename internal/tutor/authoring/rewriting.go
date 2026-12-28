package authoring

// This file rewrites texts.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// rewritingBilling is the name under which Artemis books the cost.
const rewritingBilling = "IRIS_REWRITING_PIPELINE"

// Service contains the pipelines. It is [agent.Clients] under another name, so
// that methods can be added to it.
type Service agent.Clients

// Rewrite returns the improved text in the field result. The variant of the
// request, "faq" or "problem_statement", chooses the prompt.
//
// An FAQ is also compared with the FAQs of the course. Contradictions are
// returned in inconsistencies, together with a better version and suggestions.
func (s *Service) Rewrite(ctx context.Context, request api.RewritingPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	run := agent.Run{Clients: (*agent.Clients)(s), Settings: request.Execution.Settings, Reporter: reporter}
	if request.ToBeRewritten == "" {
		return run.Failed(ctx, "Fatal error.", errors.New("you need to provide a text to rewrite"))
	}

	variant := run.Variant()
	prompt := prompts.Render("rewriting_"+variant, prompts.Data{"rewritten_text": request.ToBeRewritten})
	rewritten, err := run.Chat(ctx, llm.ChatRequest{
		Role: run.Role("rewriting_pipeline", "rewriting"), PipelineID: rewritingBilling,
		Messages: []llm.Message{llm.TextMessage("system", prompt)}, Temperature: api.Ptr(0.4),
	})
	if err != nil {
		return run.Failed(ctx, "Fatal error.", err)
	}
	answer := modeltext.UnwrapMarkdown(rewritten.Text)
	fields := callback.Fields{
		"result": answer, "inconsistencies": []string{}, "improvement": "", "suggestions": []string{},
	}

	if variant == "faq" {
		faqs, err := s.Retrieval.RetrieveFAQs(ctx, run.CourseScope(request.CourseId), answer, 10, 0.75, run.IsLocal())
		if err != nil {
			return run.Failed(ctx, "Fatal error.", err)
		}
		if len(faqs) != 0 {
			check, err := checkFAQConsistency(ctx, &run, faqs, answer)
			if err != nil {
				return run.Failed(ctx, "Fatal error.", err)
			}
			if strings.Contains(strings.ToLower(check.Type), "inconsistent") {
				var conflicts []struct {
					ID     json.RawMessage `json:"faq_id"`
					Title  string          `json:"faq_question_title"`
					Answer string          `json:"faq_question_answer"`
				}
				if err := json.Unmarshal(check.FAQs, &conflicts); err != nil {
					return run.Failed(ctx, "Fatal error.", fmt.Errorf("decode inconsistent FAQs: %w", err))
				}
				inconsistent := make([]string, len(conflicts))
				for i, faq := range conflicts {
					var id string
					if err := json.Unmarshal(faq.ID, &id); err != nil {
						id = string(faq.ID)
					}
					inconsistent[i] = fmt.Sprintf("FAQ ID: %s, Title: %s, Answer: %s", id, faq.Title, faq.Answer)
				}
				fields["inconsistencies"] = inconsistent
				if improved, ok := check.Improved.(string); ok {
					fields["improvement"] = improved
				}
				var suggestions []string
				if json.Unmarshal(check.Suggestions, &suggestions) == nil && suggestions != nil {
					fields["suggestions"] = suggestions
				}
			}
		}
	}
	return run.WithUsage(fields), nil
}

// faqConsistency is the answer of the model to the comparison. The details
// matter only if there is a contradiction. Otherwise models fill them with ""
// or "none", so they are read later.
type faqConsistency struct {
	// Type is "consistent" or "inconsistent".
	Type        string          `json:"type"`
	FAQs        json.RawMessage `json:"faqs"`
	Suggestions json.RawMessage `json:"suggestion"`
	// Improved is a string if there is a better version.
	Improved any `json:"improved version"`
}

// checkFAQConsistency asks a model whether answer contradicts the given FAQs.
func checkFAQConsistency(ctx context.Context, run *agent.Run, faqs []material.FAQ, answer string) (faqConsistency, error) {
	promptFAQs := make([]map[string]any, len(faqs))
	for i, faq := range faqs {
		promptFAQs[i] = map[string]any{
			"course_id": faq.CourseID, "faq_id": faq.FAQID, "question_title": faq.QuestionTitle,
			"question_answer": faq.QuestionAnswer, "base_url": faq.BaseURL,
		}
	}
	prompt := prompts.Render("rewriting_consistency", prompts.Data{"faqs": modeltext.JSON(promptFAQs), "final_result": answer})
	result, err := run.Chat(ctx, llm.ChatRequest{
		Role: run.Role("rewriting_pipeline", "consistency"), PipelineID: rewritingBilling,
		Messages: []llm.Message{llm.TextMessage("system", prompt)}, Temperature: api.Ptr(0.0),
	})
	var check faqConsistency
	if err != nil {
		return check, err
	}
	if err := json.Unmarshal([]byte(modeltext.UnwrapJSON(result.Text)), &check); err != nil {
		return check, fmt.Errorf("decode FAQ consistency: %w", err)
	}
	return check, nil
}
