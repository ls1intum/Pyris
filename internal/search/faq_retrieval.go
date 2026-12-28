package search

import (
	"context"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) HasFAQs(ctx context.Context, scope material.Scope) bool {
	rows, budgetSpent, err := s.findFAQs(ctx, scope, vector.Query{Limit: 1})
	if err != nil {
		slog.WarnContext(ctx, "FAQ lookup failed; continuing without FAQ retrieval", "error", err)
		return false
	}
	return len(rows) > 0 || budgetSpent
}

func (s *Service) RetrieveFAQs(ctx context.Context, scope material.Scope, query string, limit int, alpha float64, local bool) ([]material.FAQ, error) {
	if !scope.Valid() || limit <= 0 {
		return nil, nil
	}
	request := vector.Query{Properties: faqProperties, Limit: limit}
	if query != "" && local && s.cfg.LocalFAQSearchUsesKeywordsOnly() {
		request.Hybrid = &vector.Hybrid{Query: query, Alpha: 0}
	} else if query != "" {
		role := llm.Role{Pipeline: "faq_retrieval_pipeline", Name: "embedding", Local: local}
		embedding, err := s.embedQuery(ctx, role, query, false)
		if err != nil {
			return nil, err
		}
		request.Hybrid = &vector.Hybrid{Query: query, Vector: embedding, Alpha: alpha}
	}
	objects, _, err := s.findFAQs(ctx, scope, request)
	return objects, err
}

func (s *Service) findFAQs(ctx context.Context, scope material.Scope, query vector.Query) ([]material.FAQ, bool, error) {
	if !scope.Valid() {
		return nil, false, nil
	}
	scope.LectureID, scope.LectureUnitID = nil, nil
	if query.Properties == nil {
		query.Properties = []string{"base_url", "course_id"}
	}
	query.Filter = s.scopeFilter(vector.FAQs, scope)
	result := make([]material.FAQ, 0, query.Limit)
	// Legacy word tokenization may return other instances. Preserve rank order
	// across pages while accepting only exact owner matches.
	for page := range 5 {
		query.Offset = page * query.Limit
		hits, err := s.db.Search(ctx, vector.FAQs, query)
		if err != nil {
			return nil, false, err
		}
		for _, hit := range hits {
			if !scope.Matches(hit.Properties) {
				continue
			}
			id, _ := hit.Properties["faq_id"].(int)
			result = append(result, material.FAQ{
				UUID: hit.ID, BaseURL: scope.BaseURL, CourseID: scope.CourseID, FAQID: id,
				QuestionTitle:  material.Text(hit.Properties, "question_title"),
				QuestionAnswer: material.Text(hit.Properties, "question_answer"),
			})
			if len(result) == query.Limit {
				return result, false, nil
			}
		}
		if len(hits) < query.Limit {
			return result, false, nil
		}
	}
	return result, true, nil
}

var faqProperties = []string{"base_url", "course_id", "faq_id", "question_title", "question_answer"}
