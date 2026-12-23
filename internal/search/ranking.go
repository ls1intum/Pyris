package search

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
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
		texts[i] = prefixChars(text, 2000)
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
				pointer.viaPointerTier = true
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

func (s *Service) expandGlobal(ctx context.Context, p visibilityPolicy, anchors []searchCandidate) ([]searchCandidate, error) {
	keys := make([]unitKey, 0, min(len(anchors), s.cfg.GlobalSearchExpandMaxUnits))
	best := make(map[unitKey]float64)
	for _, candidate := range anchors {
		if candidate.lecture == nil {
			continue
		}
		if _, found := best[candidate.unit]; !found && len(keys) < s.cfg.GlobalSearchExpandMaxUnits {
			keys = append(keys, candidate.unit)
			best[candidate.unit] = 0
		}
		if score, found := best[candidate.unit]; found && candidate.score > score {
			best[candidate.unit] = candidate.score
		}
	}
	if len(keys) == 0 {
		return anchors, nil
	}
	group, searchCtx := guard.WithContext(ctx)
	var segments, transcripts []vector.Hit
	group.Go(func() error {
		rows, err := s.expandCollection(searchCtx, vector.LectureUnitSegments, keys, segmentProperties, vector.Filter{})
		segments = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.expandCollection(searchCtx, vector.LectureTranscriptions, keys, transcriptionProperties, vector.Equal("page_number", -1))
		transcripts = rows
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}
	siblings, err := s.mapGlobalHits(ctx, p, segments, transcripts)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(anchors)+len(siblings))
	for _, anchor := range anchors {
		seen[snippetKey(anchor)] = true
	}
	perUnit := make(map[unitKey]int)
	for _, item := range siblings {
		key := snippetKey(item)
		score, wanted := best[item.unit]
		if !wanted || seen[key] || perUnit[item.unit] >= s.cfg.GlobalSearchExpandPerUnit {
			continue
		}
		seen[key] = true
		perUnit[item.unit]++
		item.score = score
		anchors = append(anchors, item)
	}
	return anchors, nil
}

func (s *Service) expandCollection(ctx context.Context, collection string, keys []unitKey, fields []string, extra vector.Filter) ([]vector.Hit, error) {
	remaining := s.cfg.GlobalSearchExpandFetchLimit
	var hits []vector.Hit
	// Fetch in anchor order so lower-ranked units cannot exhaust the shared
	// raw-row budget ahead of the highest-ranked unit.
	for _, key := range keys {
		if remaining <= 0 {
			break
		}
		scope := Scope{BaseURL: key.baseURL, CourseID: key.courseID, LectureID: &key.lectureID, LectureUnitID: &key.unitID}
		rows, err := s.db.Search(ctx, collection, vector.Query{
			Filter:     vector.And(s.scopeFilter(collection, scope), extra),
			Properties: fields, Limit: remaining,
		})
		if err != nil {
			return nil, err
		}
		remaining -= len(rows)
		for _, row := range rows {
			if scope.matches(row.Properties) {
				hits = append(hits, row)
			}
		}
	}
	return hits, nil
}
