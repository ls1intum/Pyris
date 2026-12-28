package search

// This file puts the passages for the chat in order.

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

// rerankPassages returns the best passages. pipeline selects the reranker. If
// useSummary is true, the summaries are compared with the query instead of the
// texts.
//
// The reranker is optional. After a failure, it is not used for one minute by
// any chat, because every chat would otherwise wait for the same failure. The
// first passages in the order of the database are returned instead.
func (s *Service) rerankPassages(ctx context.Context, pipeline string, local bool, query string, passages []material.Passage, useSummary bool) []material.Passage {
	text := func(passage material.Passage) string {
		if useSummary {
			return passage.Summary
		}
		return passage.Text
	}
	// A row without text tells the model nothing, but it could take one of the
	// few places in the result.
	passages = slices.DeleteFunc(passages, func(passage material.Passage) bool { return text(passage) == "" })
	limit := min(maxRerankedPassages, len(passages))
	if limit == 0 {
		return passages
	}
	role := llm.Role{Pipeline: pipeline, Name: "reranker", Local: local}
	model, err := s.models.Resolve(role)
	if err != nil {
		return passages[:limit]
	}
	s.rerankerMu.Lock()
	isPaused := time.Now().Before(s.rerankerPausedUntil[model.ID])
	s.rerankerMu.Unlock()
	if isPaused {
		return passages[:limit]
	}

	texts := make([]string, len(passages))
	for i, passage := range passages {
		texts[i] = text(passage)
	}
	ranks, err := s.models.Rerank(ctx, role, query, texts, limit)
	if err != nil {
		if ctx.Err() == nil {
			s.rerankerMu.Lock()
			if s.rerankerPausedUntil == nil {
				s.rerankerPausedUntil = make(map[string]time.Time)
			}
			s.rerankerPausedUntil[model.ID] = time.Now().Add(time.Minute)
			s.rerankerMu.Unlock()
			slog.WarnContext(ctx, "Lecture reranker unavailable; using retrieval order", "model", model.ID, "error", err)
		}
		return passages[:limit]
	}
	ordered := make([]material.Passage, 0, limit)
	seen := make(map[int]bool, limit)
	for _, rank := range ranks {
		if rank.Index >= 0 && rank.Index < len(passages) && !seen[rank.Index] {
			seen[rank.Index] = true
			ordered = append(ordered, passages[rank.Index])
			if len(ordered) == limit {
				break
			}
		}
	}
	return ordered
}
