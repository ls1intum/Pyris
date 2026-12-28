package search

import (
	"context"
	"maps"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/vector"
)

type lectureMetadata struct {
	units         map[unitKey]vector.Hit
	slidePages    map[pageKey][]vector.Hit
	checkedSlides map[pageKey]bool
}

func (s *Service) fillLectureMetadata(ctx context.Context, baseURL string, cache *lectureMetadata, keys map[unitKey]bool, transcripts []vector.Hit) error {
	unitsNeeded := make(map[unitKey]bool)
	for key := range keys {
		if _, found := cache.units[key]; !found {
			unitsNeeded[key] = true
		}
	}
	slidesNeeded := make(map[pageKey]bool)
	for _, hit := range transcripts {
		page := getInt(hit.Properties, "page_number")
		key, ok := unitFor(hit)
		if ok && key.baseURL == baseURL && page != nil && *page > 0 {
			if position := (pageKey{key, *page}); !cache.checkedSlides[position] {
				slidesNeeded[position] = true
			}
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		units, err := s.unitMetadata(fetchCtx, baseURL, unitsNeeded, unitProperties)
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

func (c *lectureMetadata) visiblePassage(hit vector.Hit, collection string, now time.Time) (Passage, bool) {
	key, hasKey := unitFor(hit)
	unit := c.units[key]
	if !hasKey || unit.ID == "" || !unitReleased(unit, now) {
		return Passage{}, false
	}
	if collection == vector.LectureTranscriptions {
		page := getInt(hit.Properties, "page_number")
		if page == nil || !transcriptionVisible(hit, unit, c.slidePages[pageKey{key, *page}], now) {
			return Passage{}, false
		}
	} else if !slideVisible(hit, now) {
		return Passage{}, false
	}
	return passageFromHit(hit, unit, key, collection), true
}

func (c *lectureMetadata) visiblePositions(hits []vector.Hit, collection string, now time.Time, keys []pageKey) []Passage {
	byPage := make(map[pageKey][]Passage)
	for _, row := range hits {
		if passage, ok := c.visiblePassage(row, collection, now); ok && passage.PageNumber != nil {
			unit, _ := unitFor(row)
			key := pageKey{unit, *passage.PageNumber}
			// A video without slides has all its rows on one page. The reranker
			// need not read an entire recording to add to the best matches.
			if collection == vector.LectureTranscriptions && len(byPage[key]) == lectureTranscriptRows {
				continue
			}
			byPage[key] = append(byPage[key], passage)
		}
	}
	var result []Passage
	for _, key := range keys {
		result = append(result, byPage[key]...)
		delete(byPage, key)
	}
	return result
}
