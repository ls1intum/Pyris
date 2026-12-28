package search

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

func (s *Service) rerankPassages(ctx context.Context, pipeline string, local bool, query string, docs []material.Passage, summary bool) []material.Passage {
	text := func(doc material.Passage) string {
		if summary {
			return doc.Summary
		}
		return doc.Text
	}
	// A row without text tells the model nothing, but it could take one of the
	// few places in the result.
	docs = slices.DeleteFunc(docs, func(doc material.Passage) bool { return text(doc) == "" })
	limit := min(lectureTop, len(docs))
	if limit == 0 {
		return docs
	}
	role := llm.Role{Pipeline: pipeline, Name: "reranker", Local: local}
	model, err := s.models.Resolve(role)
	if err != nil {
		return docs[:limit]
	}
	s.rerankMu.Lock()
	coolingDown := time.Now().Before(s.rerankFailures[model.ID])
	s.rerankMu.Unlock()
	if coolingDown {
		return docs[:limit]
	}

	texts := make([]string, len(docs))
	for i, doc := range docs {
		texts[i] = text(doc)
	}
	ranks, err := s.models.Rerank(ctx, role, query, texts, limit)
	if err != nil {
		if ctx.Err() == nil {
			s.rerankMu.Lock()
			if s.rerankFailures == nil {
				s.rerankFailures = make(map[string]time.Time)
			}
			s.rerankFailures[model.ID] = time.Now().Add(time.Minute)
			s.rerankMu.Unlock()
			slog.WarnContext(ctx, "Lecture reranker unavailable; using retrieval order", "model", model.ID, "error", err)
		}
		return docs[:limit]
	}
	ordered := make([]material.Passage, 0, limit)
	seen := make(map[int]bool, limit)
	for _, rank := range ranks {
		if rank.Index >= 0 && rank.Index < len(docs) && !seen[rank.Index] {
			seen[rank.Index] = true
			ordered = append(ordered, docs[rank.Index])
			if len(ordered) == limit {
				break
			}
		}
	}
	return ordered
}
