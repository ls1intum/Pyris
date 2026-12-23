package search

import (
	"context"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) ContextContent(ctx context.Context, scope Scope, pages []ContextPage, timestamps []ContextTimestamp) (LectureContent, error) {
	if !scope.valid() || len(pages)+len(timestamps) == 0 {
		return LectureContent{}, nil
	}
	now := time.Now()
	pageFilters := make([]vector.Filter, 0, len(pages))
	pagesWanted := make(map[ContextPage]bool, len(pages))
	for _, page := range pages {
		if !pagesWanted[page] {
			pagesWanted[page] = true
			pageFilters = append(pageFilters, vector.And(
				vector.Equal("lecture_unit_id", page.LectureUnitID), vector.Equal("page_number", page.Page),
			))
		}
	}
	timeFilters := make([]vector.Filter, 0, len(timestamps))
	timesWanted := make(map[int][]float64)
	for _, event := range timestamps {
		timesWanted[event.LectureUnitID] = append(timesWanted[event.LectureUnitID], event.Timestamp)
		timeFilters = append(timeFilters, vector.And(
			vector.Equal("lecture_unit_id", event.LectureUnitID),
			vector.LessThanEqual("segment_start_time", event.Timestamp),
			vector.GreaterThan("segment_end_time", event.Timestamp),
		))
	}

	var chunks, transcripts []vector.Hit
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		rows, err := s.fetchPositions(fetchCtx, scope, vector.Lectures, slideProperties, pageFilters)
		for _, row := range rows {
			page := getInt(row.Properties, "page_number")
			unit, ok := row.Properties["lecture_unit_id"].(int)
			if ok && page != nil && pagesWanted[ContextPage{unit, *page}] {
				chunks = append(chunks, row)
			}
		}
		return err
	})
	group.Go(func() error {
		rows, err := s.fetchPositions(fetchCtx, scope, vector.LectureTranscriptions, transcriptionProperties, timeFilters)
		for _, row := range rows {
			unit, _ := row.Properties["lecture_unit_id"].(int)
			start, hasStart := row.Properties["segment_start_time"].(float64)
			end, hasEnd := row.Properties["segment_end_time"].(float64)
			for _, timestamp := range timesWanted[unit] {
				if hasStart && hasEnd && start <= timestamp && timestamp < end {
					transcripts = append(transcripts, row)
					break
				}
			}
		}
		return err
	})
	if err := group.Wait(); err != nil {
		return LectureContent{}, err
	}
	cache := lectureMetadata{
		units: make(map[unitKey]vector.Hit), slidePages: make(map[pageKey][]vector.Hit), checkedSlides: make(map[pageKey]bool),
	}
	if err := s.fillLectureMetadata(ctx, scope.BaseURL, &cache, collectUnitKeys(scope.BaseURL, chunks, transcripts), transcripts); err != nil {
		return LectureContent{}, err
	}
	result := LectureContent{}
	for _, hit := range chunks {
		if passage, ok := cache.visiblePassage(hit, vector.Lectures, now); ok {
			result.PageChunks = append(result.PageChunks, passage)
		}
	}
	for _, hit := range transcripts {
		if passage, ok := cache.visiblePassage(hit, vector.LectureTranscriptions, now); ok {
			result.Transcriptions = append(result.Transcriptions, passage)
		}
	}
	return result, nil
}

func (s *Service) fetchPositions(ctx context.Context, scope Scope, collection string, props []string, positions []vector.Filter) ([]vector.Hit, error) {
	if len(positions) == 0 {
		return nil, nil
	}
	hits, err := s.db.Search(ctx, collection, vector.Query{
		Filter:     vector.And(s.scopeFilter(collection, scope), vector.Or(positions...)),
		Properties: props, Limit: retrievalCeiling,
	})
	if err != nil {
		return nil, err
	}
	owned := hits[:0]
	for _, hit := range hits {
		if scope.matches(hit.Properties) {
			owned = append(owned, hit)
		}
	}
	return owned, nil
}

func (s *Service) expandLectureSegments(ctx context.Context, scope Scope, now time.Time, cache *lectureMetadata, segments []Passage, withTranscripts bool) ([]Passage, []Passage, error) {
	var slides, transcripts []vector.Hit
	slideKeys := make([]pageKey, 0, len(segments))
	transcriptKeys := make([]pageKey, 0, len(segments))
	for _, segment := range segments {
		key := unitKey{segment.BaseURL, segment.CourseID, segment.LectureID, segment.LectureUnitID}
		if segment.PageNumber != nil {
			slideKeys = append(slideKeys, pageKey{key, *segment.PageNumber})
		}
		if withTranscripts && segment.DisplayPageNumber != nil &&
			(*segment.DisplayPageNumber != -1 || segment.PageNumber != nil && *segment.PageNumber == -1) {
			transcriptKeys = append(transcriptKeys, pageKey{key, *segment.DisplayPageNumber})
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		rows, err := s.fetchPositions(fetchCtx, scope, vector.Lectures, slideProperties, pageFilters(slideKeys))
		slides = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.fetchPositions(fetchCtx, scope, vector.LectureTranscriptions, transcriptionProperties, pageFilters(transcriptKeys))
		transcripts = rows
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	if err := s.fillLectureMetadata(ctx, scope.BaseURL, cache, nil, transcripts); err != nil {
		return nil, nil, err
	}
	return cache.visiblePositions(slides, vector.Lectures, now, slideKeys),
		cache.visiblePositions(transcripts, vector.LectureTranscriptions, now, transcriptKeys), nil
}

func pageFilters(keys []pageKey) []vector.Filter {
	filters := make([]vector.Filter, 0, len(keys))
	seen := make(map[pageKey]bool, len(keys))
	for _, key := range keys {
		if !seen[key] {
			seen[key] = true
			filters = append(filters, vector.And(
				vector.Equal("lecture_id", key.unit.lectureID),
				vector.Equal("lecture_unit_id", key.unit.unitID),
				vector.Equal("page_number", key.page),
			))
		}
	}
	return filters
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
