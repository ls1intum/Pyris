package search

// This file reads the content at known positions instead of searching for it.

import (
	"context"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// ContentAt returns the slides and the parts of the transcript that a user
// looks at. Hidden content is left out.
func (s *Service) ContentAt(ctx context.Context, scope material.Scope, pages []material.SlidePosition, timestamps []material.VideoPosition) (material.LectureContent, error) {
	if !scope.Valid() || len(pages)+len(timestamps) == 0 {
		return material.LectureContent{}, nil
	}
	now := time.Now()
	pageFilters := make([]vector.Filter, 0, len(pages))
	pagesWanted := make(map[material.SlidePosition]bool, len(pages))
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
			// A part of the transcript includes its start but not its end, so a
			// moment belongs to one part.
			vector.GreaterThan("segment_end_time", event.Timestamp),
		))
	}

	var chunks, transcripts []vector.Hit
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		rows, err := s.rowsAt(fetchCtx, scope, vector.Lectures, material.SlideProperties, pageFilters)
		for _, row := range rows {
			page := material.Number(row.Properties, "page_number")
			unit, ok := row.Properties["lecture_unit_id"].(int)
			if ok && page != nil && pagesWanted[material.SlidePosition{LectureUnitID: unit, Page: *page}] {
				chunks = append(chunks, row)
			}
		}
		return err
	})
	group.Go(func() error {
		rows, err := s.rowsAt(fetchCtx, scope, vector.LectureTranscriptions, material.TranscriptionProperties, timeFilters)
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
		return material.LectureContent{}, err
	}
	cache := unitCache{
		units: make(map[material.UnitKey]vector.Hit), slidePages: make(map[material.PageKey][]vector.Hit), checkedSlides: make(map[material.PageKey]bool),
	}
	if err := s.loadUnits(ctx, scope.BaseURL, &cache, material.UnitsOf(scope.BaseURL, chunks, transcripts), transcripts); err != nil {
		return material.LectureContent{}, err
	}
	result := material.LectureContent{}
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

// rowsAt returns the rows in the scope that match one of the positions.
func (s *Service) rowsAt(ctx context.Context, scope material.Scope, collection string, properties []string, positions []vector.Filter) ([]vector.Hit, error) {
	if len(positions) == 0 {
		return nil, nil
	}
	hits, err := s.db.Search(ctx, collection, vector.Query{
		Filter:     vector.And(s.scopeFilter(collection, scope), vector.Or(positions...)),
		Properties: properties, Limit: maxSearchRows,
	})
	if err != nil {
		return nil, err
	}
	owned := hits[:0]
	for _, hit := range hits {
		if scope.Matches(hit.Properties) {
			owned = append(owned, hit)
		}
	}
	return owned, nil
}

// sourcesOfSummaries returns the slides and the parts of the transcript from
// which the given summaries were written. A summary is easier to find, but its
// sources contain the details and can be cited.
func (s *Service) sourcesOfSummaries(ctx context.Context, scope material.Scope, now time.Time, cache *unitCache, segments []material.Passage, withTranscripts bool) ([]material.Passage, []material.Passage, error) {
	var slides, transcripts []vector.Hit
	slideKeys := make([]material.PageKey, 0, len(segments))
	transcriptKeys := make([]material.PageKey, 0, len(segments))
	for _, segment := range segments {
		key := material.UnitKey{BaseURL: segment.BaseURL, CourseID: segment.CourseID, LectureID: segment.LectureID, LectureUnitID: segment.LectureUnitID}
		if segment.PageNumber != nil {
			slideKeys = append(slideKeys, material.PageKey{Unit: key, Page: *segment.PageNumber})
		}
		// Transcripts are connected by the printed number. A summary without
		// one has no transcript, unless it belongs to a video without slides.
		if withTranscripts && segment.DisplayPageNumber != nil &&
			(*segment.DisplayPageNumber != -1 || segment.PageNumber != nil && *segment.PageNumber == -1) {
			transcriptKeys = append(transcriptKeys, material.PageKey{Unit: key, Page: *segment.DisplayPageNumber})
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		rows, err := s.rowsAt(fetchCtx, scope, vector.Lectures, material.SlideProperties, pageFilters(slideKeys))
		slides = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.rowsAt(fetchCtx, scope, vector.LectureTranscriptions, material.TranscriptionProperties, pageFilters(transcriptKeys))
		transcripts = rows
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	if err := s.loadUnits(ctx, scope.BaseURL, cache, nil, transcripts); err != nil {
		return nil, nil, err
	}
	return cache.visiblePassagesAt(slides, vector.Lectures, now, slideKeys),
		cache.visiblePassagesAt(transcripts, vector.LectureTranscriptions, now, transcriptKeys), nil
}

// pageFilters returns one filter for each different page.
func pageFilters(keys []material.PageKey) []vector.Filter {
	filters := make([]vector.Filter, 0, len(keys))
	seen := make(map[material.PageKey]bool, len(keys))
	for _, key := range keys {
		if !seen[key] {
			seen[key] = true
			filters = append(filters, vector.And(
				vector.Equal("lecture_id", key.Unit.LectureID),
				vector.Equal("lecture_unit_id", key.Unit.LectureUnitID),
				vector.Equal("page_number", key.Page),
			))
		}
	}
	return filters
}
