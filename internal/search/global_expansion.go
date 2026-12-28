package search

import (
	"context"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) expandGlobal(ctx context.Context, p visibilityPolicy, anchors []searchCandidate) ([]searchCandidate, error) {
	keys := make([]material.UnitKey, 0, min(len(anchors), s.cfg.GlobalSearchExpandMaxUnits))
	best := make(map[material.UnitKey]float64)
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
		rows, err := s.expandCollection(searchCtx, vector.LectureUnitSegments, keys, material.SegmentProperties, vector.Filter{})
		segments = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.expandCollection(searchCtx, vector.LectureTranscriptions, keys, material.TranscriptionProperties, vector.Equal("page_number", -1))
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
	perUnit := make(map[material.UnitKey]int)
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

func (s *Service) expandCollection(ctx context.Context, collection string, keys []material.UnitKey, fields []string, extra vector.Filter) ([]vector.Hit, error) {
	remaining := s.cfg.GlobalSearchExpandFetchLimit
	var hits []vector.Hit
	// Fetch in anchor order so lower-ranked units cannot exhaust the shared
	// raw-row budget ahead of the highest-ranked unit.
	for _, key := range keys {
		if remaining <= 0 {
			break
		}
		scope := material.Scope{BaseURL: key.BaseURL, CourseID: key.CourseID, LectureID: &key.LectureID, LectureUnitID: &key.LectureUnitID}
		rows, err := s.db.Search(ctx, collection, vector.Query{
			Filter:     vector.And(s.scopeFilter(collection, scope), extra),
			Properties: fields, Limit: remaining,
		})
		if err != nil {
			return nil, err
		}
		remaining -= len(rows)
		for _, row := range rows {
			if scope.Matches(row.Properties) {
				hits = append(hits, row)
			}
		}
	}
	return hits, nil
}
