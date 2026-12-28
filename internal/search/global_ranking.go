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
	globalCandidateMax = 60
	pointerMax         = 3
)

func (s *Service) rankGlobal(ctx context.Context, q globalQuery, recalled, entities []searchCandidate) []searchCandidate {
	fallback := func() []searchCandidate {
		return slices.Concat(recalled[:min(len(recalled), q.limit)], entities[:min(len(entities), pointerMax)])
	}
	if !q.forAnswer && !s.cfg.GlobalSearchRerankResultsList || len(recalled)+len(entities) == 0 {
		return fallback()
	}
	role := llm.Role{Pipeline: globalPipeline, Name: "reranker", Local: q.local}
	model, err := s.models.Resolve(role)
	if err != nil {
		role.Pipeline = lecturePipeline
		model, err = s.models.Resolve(role)
	}
	if err != nil || model.Type == "passthrough_reranker" {
		return fallback()
	}

	selected := slices.Concat(recalled[:min(len(recalled), globalCandidateMax-len(entities))], entities)
	texts := make([]string, len(selected))
	for i, candidate := range selected {
		text := candidate.snippet()
		if text == "" && candidate.lecture != nil {
			text = candidate.lecture.LectureUnit.Name
		}
		texts[i] = pythontext.Prefix(text, 2000)
	}
	timeout := time.Duration(s.cfg.GlobalSearchRerankListTimeoutS * float64(time.Second))
	if q.forAnswer {
		timeout = 4 * time.Second
	}
	rankCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ranks, err := s.models.Rerank(rankCtx, role, q.query, texts, len(texts))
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

	above := selected
	if model.RerankFloorCalibrated {
		for i, candidate := range selected {
			if candidate.score < s.cfg.GlobalSearchRerankFloor {
				above = selected[:i]
				break
			}
		}
	}
	count := min(len(above), q.limit)
	result := slices.Clone(above[:count])
	lectures, cards := 0, 0
	for _, candidate := range result {
		if candidate.entity == nil {
			lectures++
		} else {
			cards++
		}
	}
	// Reserve a context slot for lecture material and two slots for distinct
	// above-floor entity cards when either kind was crowded out.
	for _, candidate := range above[count:] {
		if lectures == 0 && candidate.entity == nil {
			result = append(result, candidate)
			lectures++
		} else if cards < 2 && candidate.entity != nil {
			result = append(result, candidate)
			cards++
		}
		if lectures > 0 && cards >= 2 {
			break
		}
	}
	if len(entities) > 0 && cards == 0 {
		for _, candidate := range selected {
			if candidate.entity != nil {
				pointer := *candidate.entity
				pointer.ViaPointerTier = true
				candidate.entity = &pointer
				result = append(result, candidate)
				cards++
				if cards == pointerMax {
					break
				}
			}
		}
	}
	return result
}
