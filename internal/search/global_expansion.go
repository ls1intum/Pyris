package search

// This file adds further passages of the best lecture units to the sources of
// an answer.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// expandUnits appends passages from the units of the best candidates. anchors
// are the ranked candidates, best first.
//
// In the ranking, all passages of a unit compete for a place, although the
// answer is known to be somewhere in this unit. The additional passages are
// read directly. They come after the ranked ones and get the score of their
// unit.
func (s *Service) expandUnits(ctx context.Context, policy visibilityPolicy, anchors []searchCandidate) ([]searchCandidate, error) {
	keys := make([]material.UnitKey, 0, min(len(anchors), s.cfg.GlobalSearchExpandMaxUnits))
	bestScores := make(map[material.UnitKey]float64)
	for _, candidate := range anchors {
		if candidate.lecture == nil {
			continue
		}
		if _, found := bestScores[candidate.unit]; !found && len(keys) < s.cfg.GlobalSearchExpandMaxUnits {
			keys = append(keys, candidate.unit)
			bestScores[candidate.unit] = 0
		}
		if score, found := bestScores[candidate.unit]; found && candidate.score > score {
			bestScores[candidate.unit] = candidate.score
		}
	}
	if len(keys) == 0 {
		return anchors, nil
	}
	group, searchCtx := guard.WithContext(ctx)
	var segments, transcripts []vector.Hit
	group.Go(func() error {
		rows, err := s.unitRows(searchCtx, vector.LectureUnitSegments, keys, material.SegmentProperties, vector.Filter{})
		segments = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.unitRows(searchCtx, vector.LectureTranscriptions, keys, material.TranscriptionProperties, vector.Equal("page_number", -1))
		transcripts = rows
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}
	siblings, err := s.candidatesFromHits(ctx, policy, segments, transcripts)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(anchors)+len(siblings))
	for _, anchor := range anchors {
		seen[snippetKey(anchor)] = true
	}
	addedPerUnit := make(map[material.UnitKey]int)
	for _, sibling := range siblings {
		key := snippetKey(sibling)
		score, wanted := bestScores[sibling.unit]
		if !wanted || seen[key] || addedPerUnit[sibling.unit] >= s.cfg.GlobalSearchExpandPerUnit {
			continue
		}
		seen[key] = true
		addedPerUnit[sibling.unit]++
		sibling.score = score
		anchors = append(anchors, sibling)
	}
	return anchors, nil
}

// unitRows reads the rows of the given units that meet condition.
func (s *Service) unitRows(ctx context.Context, collection string, keys []material.UnitKey, properties []string, condition vector.Filter) ([]vector.Hit, error) {
	remaining := s.cfg.GlobalSearchExpandFetchLimit
	var hits []vector.Hit
	// One unit after the other: a unit further down must not take the rows of
	// the best one.
	for _, key := range keys {
		if remaining <= 0 {
			break
		}
		scope := material.Scope{BaseURL: key.BaseURL, CourseID: key.CourseID, LectureID: &key.LectureID, LectureUnitID: &key.LectureUnitID}
		rows, err := s.db.Search(ctx, collection, vector.Query{
			Filter:     vector.And(s.scopeFilter(collection, scope), condition),
			Properties: properties, Limit: remaining,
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
