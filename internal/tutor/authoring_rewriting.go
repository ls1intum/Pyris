package tutor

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
)

const rewritingBilling = "IRIS_REWRITING_PIPELINE"

func (s *Service) Rewrite(ctx context.Context, dto api.RewritingPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, settings: dto.Execution.Settings, reporter: cb}
	if dto.ToBeRewritten == "" {
		return r.failed(ctx, "Fatal error.", errors.New("you need to provide a text to rewrite"))
	}

	variant := r.variant()
	prompt := renderPrompt("rewriting_"+variant, promptData{"rewritten_text": dto.ToBeRewritten})
	rewritten, err := r.chat(ctx, llm.ChatRequest{
		Role: r.role("rewriting_pipeline", "rewriting"), PipelineID: rewritingBilling,
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.4),
	})
	if err != nil {
		return r.failed(ctx, "Fatal error.", err)
	}
	answer := unwrapMarkdown(rewritten.Text)
	fields := callback.Fields{
		"result": answer, "inconsistencies": []string{}, "improvement": "", "suggestions": []string{},
	}

	if variant == "faq" {
		faqs, err := s.retrieval.RetrieveFAQs(ctx, r.scope(dto.CourseId), answer, 10, 0.75, r.local())
		if err != nil {
			return r.failed(ctx, "Fatal error.", err)
		}
		if len(faqs) != 0 {
			check, err := r.checkFAQConsistency(ctx, faqs, answer)
			if err != nil {
				return r.failed(ctx, "Fatal error.", err)
			}
			if strings.Contains(strings.ToLower(check.Type), "inconsistent") {
				var conflicts []struct {
					ID     json.RawMessage `json:"faq_id"`
					Title  string          `json:"faq_question_title"`
					Answer string          `json:"faq_question_answer"`
				}
				if err := json.Unmarshal(check.FAQs, &conflicts); err != nil {
					return r.failed(ctx, "Fatal error.", fmt.Errorf("decode inconsistent FAQs: %w", err))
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
	return r.complete(fields), nil
}

// The details matter only for an inconsistent answer. For a consistent one,
// models fill them with "" or "none".
type faqConsistency struct {
	Type        string          `json:"type"`
	FAQs        json.RawMessage `json:"faqs"`
	Suggestions json.RawMessage `json:"suggestion"`
	Improved    any             `json:"improved version"`
}

func (r *run) checkFAQConsistency(ctx context.Context, faqs []material.FAQ, answer string) (faqConsistency, error) {
	promptFAQs := make([]map[string]any, len(faqs))
	for i, faq := range faqs {
		promptFAQs[i] = map[string]any{
			"course_id": faq.CourseID, "faq_id": faq.FAQID, "question_title": faq.QuestionTitle,
			"question_answer": faq.QuestionAnswer, "base_url": faq.BaseURL,
		}
	}
	prompt := renderPrompt("rewriting_consistency", promptData{"faqs": jsonText(promptFAQs), "final_result": answer})
	result, err := r.chat(ctx, llm.ChatRequest{
		Role: r.role("rewriting_pipeline", "consistency"), PipelineID: rewritingBilling,
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.0),
	})
	var check faqConsistency
	if err != nil {
		return check, err
	}
	if err := json.Unmarshal([]byte(unwrapJSON(result.Text)), &check); err != nil {
		return check, fmt.Errorf("decode FAQ consistency: %w", err)
	}
	return check, nil
}
