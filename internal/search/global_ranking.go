package search

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

const (
	maxRerankedCandidates = 60
	maxPointerCards       = 3
)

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
	// Reserve a context slot for lecture material and two slots for distinct
	// above-floor entity cards when either kind was crowded out.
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
