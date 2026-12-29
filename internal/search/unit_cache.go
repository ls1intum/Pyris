package search

// This file remembers unit rows during one search.

import (
	"context"
	"maps"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// unitCache contains what is needed to show a passage and to check its
// visibility. One search reads several collections in several steps, and most
// rows belong to a few units.
type unitCache struct {
	// units contains the row of each unit. A unit that does not exist has an
	// empty row, so it is not requested again.
	units map[material.UnitKey]vector.Hit
	// slidePages contains the slides for each printed number that occurs in a
	// transcript.
	slidePages map[material.PageKey][]vector.Hit
	// checkedSlides contains the pages that were requested, also those without
	// a slide.
	checkedSlides map[material.PageKey]bool
}

// loadUnits reads what is missing in cache for the given units and for the
// slides of transcripts.
func (s *Service) loadUnits(ctx context.Context, baseURL string, cache *unitCache, keys map[material.UnitKey]bool, transcripts []vector.Hit) error {
	unitsNeeded := make(map[material.UnitKey]bool)
	for key := range keys {
		if _, found := cache.units[key]; !found {
			unitsNeeded[key] = true
		}
	}
	slidesNeeded := make(map[material.PageKey]bool)
	for _, hit := range transcripts {
		page := material.Number(hit.Properties, "page_number")
		key, ok := material.UnitOf(hit)
		if ok && key.BaseURL == baseURL && page != nil && *page > 0 {
			if position := (material.PageKey{Unit: key, Page: *page}); !cache.checkedSlides[position] {
				slidesNeeded[position] = true
			}
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		units, err := s.unitRowsByKey(fetchCtx, baseURL, unitsNeeded, material.UnitProperties)
		for key := range unitsNeeded {
			cache.units[key] = units[key]
		}
		return err
	})
	group.Go(func() error {
		slides, err := s.slidesByDisplayPage(fetchCtx, baseURL, slidesNeeded)
		maps.Copy(cache.slidePages, slides)
		maps.Copy(cache.checkedSlides, slidesNeeded)
		return err
	})
	return group.Wait()
}

// visiblePassage returns the passage for a row if a student may see it. Load
// the unit first.
func (c *unitCache) visiblePassage(hit vector.Hit, collection string, now time.Time) (material.Passage, bool) {
	key, hasKey := material.UnitOf(hit)
	unit := c.units[key]
	if !hasKey || unit.ID == "" || !material.UnitReleased(unit, now) {
		return material.Passage{}, false
	}
	if collection == vector.LectureTranscriptions {
		page := material.Number(hit.Properties, "page_number")
		if page == nil || !material.TranscriptionVisible(hit, unit, c.slidePages[material.PageKey{Unit: key, Page: *page}], now) {
			return material.Passage{}, false
		}
	} else if !material.SlideVisible(hit, now) {
		return material.Passage{}, false
	}
	return material.PassageFromHit(hit, unit, key, collection), true
}

// visiblePassagesAt returns the visible passages of the given pages, in the
// order of keys.
func (c *unitCache) visiblePassagesAt(hits []vector.Hit, collection string, now time.Time, keys []material.PageKey) []material.Passage {
	byPage := make(map[material.PageKey][]material.Passage)
	for _, row := range hits {
		if passage, ok := c.visiblePassage(row, collection, now); ok && passage.PageNumber != nil {
			unit, _ := material.UnitOf(row)
			key := material.PageKey{Unit: unit, Page: *passage.PageNumber}
			// A video without slides has all its rows on one page. The reranker
			// does not need the whole recording to complete the best matches.
			if collection == vector.LectureTranscriptions && len(byPage[key]) == maxTranscriptRowsPerPage {
				continue
			}
			byPage[key] = append(byPage[key], passage)
		}
	}
	var result []material.Passage
	for _, key := range keys {
		result = append(result, byPage[key]...)
		delete(byPage, key)
	}
	return result
}
