package search

// This file puts candidates in order and chooses those that are used.

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

// Limits of the ranking.
const (
	// maxRerankedCandidates limits one request to the reranker. The entities
	// always get their places, passages fill the rest.
	maxRerankedCandidates = 60
	// maxPointerCards is the number of entities that are only hints.
	maxPointerCards = 3
)

// rankCandidates returns the best candidates. recalled are passages in the
// order of the database, entities have no order that can be compared with it.
//
// Without a working reranker, the best passages come first and the first
// entities after them. With a reranker, everything is on one scale, and these
// rules apply:
//
//   - Candidates below the floor are dropped if the floor fits this reranker.
//   - One passage and two entities get a place even if the other kind fills the
//     first ranks. A question can be about either.
//   - If no entity is good enough, the best three become hints, see
//     [entity.Source].
func (s *Service) rankCandidates(ctx context.Context, query globalQuery, recalled, entities []searchCandidate) []searchCandidate {
	fallback := func() []searchCandidate {
		return slices.Concat(recalled[:min(len(recalled), query.limit)], entities[:min(len(entities), maxPointerCards)])
	}
	if !query.forAnswer && !s.cfg.GlobalSearchRerankResultsList || len(recalled)+len(entities) == 0 {
		return fallback()
	}
	role := llm.Role{Pipeline: globalPipeline, Name: "reranker", Local: query.local}
	model, err := s.models.Resolve(role)
	if err != nil {
		// Without a reranker of its own, the global search uses that of the
		// lecture search.
		role.Pipeline = lecturePipeline
		model, err = s.models.Resolve(role)
	}
	if err != nil || model.Type == "passthrough_reranker" {
		return fallback()
	}

	selected := slices.Concat(recalled[:min(len(recalled), maxRerankedCandidates-len(entities))], entities)
	texts := make([]string, len(selected))
	for i, candidate := range selected {
		text := candidate.snippet()
		if text == "" && candidate.lecture != nil {
			text = candidate.lecture.LectureUnit.Name
		}
		texts[i] = pythontext.Prefix(text, 2000)
	}
	timeout := time.Duration(s.cfg.GlobalSearchRerankListTimeoutSeconds * float64(time.Second))
	if query.forAnswer {
		timeout = 4 * time.Second
	}
	rerankCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ranks, err := s.models.Rerank(rerankCtx, role, query.text, texts, len(texts))
	if err != nil || len(ranks) == 0 {
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "Global search reranker unavailable; using retrieval order", "model", model.ID, "error", err)
		}
		return fallback()
	}
	// A candidate that the reranker leaves out gets the lowest score.
	for i := range selected {
		selected[i].score = 0
	}
	for _, rank := range ranks {
		if rank.Index >= 0 && rank.Index < len(selected) {
			selected[rank.Index].score = rank.Score
		}
	}
	sortCandidates(selected)

	aboveFloor := selected
	if model.RerankFloorCalibrated {
		for i, candidate := range selected {
			if candidate.score < s.cfg.GlobalSearchRerankFloor {
				aboveFloor = selected[:i]
				break
			}
		}
	}
	count := min(len(aboveFloor), query.limit)
	result := slices.Clone(aboveFloor[:count])
	lectureCount, cardCount := 0, 0
	for _, candidate := range result {
		if candidate.entity == nil {
			lectureCount++
		} else {
			cardCount++
		}
	}
	// Add the best candidate of a kind that is missing so far.
	for _, candidate := range aboveFloor[count:] {
		if lectureCount == 0 && candidate.entity == nil {
			result = append(result, candidate)
			lectureCount++
		} else if cardCount < 2 && candidate.entity != nil {
			result = append(result, candidate)
			cardCount++
		}
		if lectureCount > 0 && cardCount >= 2 {
			break
		}
	}
	if len(entities) > 0 && cardCount == 0 {
		for _, candidate := range selected {
			if candidate.entity != nil {
				pointer := *candidate.entity
				pointer.ViaPointerTier = true
				candidate.entity = &pointer
				result = append(result, candidate)
				cardCount++
				if cardCount == maxPointerCards {
					break
				}
			}
		}
	}
	return result
}
