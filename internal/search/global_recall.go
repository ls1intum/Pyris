package search

// This file finds passages for a global search and turns rows into results.
//
// Two collections are searched: summaries of slides, and transcripts of videos
// without slides. The slides themselves are not searched, because the summaries
// contain their text and what was said about them.

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// globalRowsPerCollection is the smallest number of rows that a search asks a
// collection for.
const globalRowsPerCollection = 25

// uselessSummary matches sentences that the summary model writes for an empty
// slide or a silent part of a video.
var uselessSummary = regexp.MustCompile(`(?i)^(?:there is no content|no spoken content|solely of repeated|single (?:word|phrase|character|letter)\s*:)`)

// findVisibleCandidates searches until enough candidates are found that the
// user may see, or until there are no more rows. hybrid contains the question,
// its vector and the weight.
//
// The rights cannot be part of the database query completely. If many of the
// best rows are hidden, a single search could return nothing although there is
// something to find. The number of rows is therefore doubled until each
// collection has given enough. An answer first tries only the rows before the
// score drops, see [vector.Query].
func (s *Service) findVisibleCandidates(ctx context.Context, query globalQuery, hybrid vector.Hybrid) ([]searchCandidate, error) {
	depth := max(query.limit, globalRowsPerCollection)
	useAutocut := query.forAnswer
	allowed, excluded := setOf(query.policy.allowedCourses), setOf(query.policy.excludedCourses)
	for {
		segments, transcripts, err := s.searchGlobalCollections(ctx, query.policy, &hybrid, depth, useAutocut)
		if err != nil {
			return nil, err
		}
		segmentsExhausted := !useAutocut && len(segments) < depth
		transcriptsExhausted := !useAutocut && len(transcripts) < depth
		segments = permittedHits(segments, query.policy, allowed, excluded)
		transcripts = permittedHits(transcripts, query.policy, allowed, excluded)
		candidates, err := s.candidatesFromHits(ctx, query.policy, segments, transcripts)
		if err != nil {
			return nil, err
		}
		distinct := dropDuplicateSnippets(candidates)
		slideCount, videoCount := 0, 0
		for _, candidate := range distinct {
			if candidate.lecture.LectureUnit.SourceType == "lecture_unit_video" {
				videoCount++
			} else {
				slideCount++
			}
		}
		if len(distinct) >= query.limit && (segmentsExhausted || slideCount >= query.limit) &&
			(transcriptsExhausted || videoCount >= query.limit) {
			return distinct, nil
		}
		// A short result does not mean that there are no more rows. The
		// database has only cut it.
		if useAutocut {
			useAutocut = false
			continue
		}
		if segmentsExhausted && transcriptsExhausted || depth >= s.cfg.GlobalSearchLaneDepthMax {
			return distinct, nil
		}
		depth = min(depth*2, s.cfg.GlobalSearchLaneDepthMax)
	}
}

// searchGlobalCollections searches both collections at the same time and
// returns summaries and transcripts.
func (s *Service) searchGlobalCollections(ctx context.Context, policy visibilityPolicy, hybrid *vector.Hybrid, depth int, useAutocut bool) ([]vector.Hit, []vector.Hit, error) {
	var courseFilter vector.Filter
	if len(policy.allowedCourses) > 0 {
		courseFilter = vector.ContainsAny("course_id", policy.allowedCourses)
	}
	if len(policy.excludedCourses) > 0 {
		courseFilter = vector.And(courseFilter, vector.ContainsNone("course_id", policy.excludedCourses))
	}
	autocut := 0
	if useAutocut {
		autocut = 2
	}
	group, searchCtx := guard.WithContext(ctx)
	var segments, transcripts []vector.Hit
	group.Go(func() error {
		rows, err := s.db.Search(searchCtx, vector.LectureUnitSegments, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureUnitSegments, policy.baseURL), courseFilter),
			Properties: material.SegmentProperties, Limit: depth, Autocut: autocut, Hybrid: hybrid,
		})
		segments = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.db.Search(searchCtx, vector.LectureTranscriptions, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureTranscriptions, policy.baseURL), courseFilter, vector.Equal("page_number", -1)),
			Properties: material.TranscriptionProperties, Limit: depth, Autocut: autocut, Hybrid: hybrid,
		})
		transcripts = rows
		return err
	})
	err := group.Wait()
	return segments, transcripts, err
}

// permittedHits keeps the rows of permitted courses in the right installation.
// It reuses the memory of hits.
func permittedHits(hits []vector.Hit, policy visibilityPolicy, allowed, excluded map[int]bool) []vector.Hit {
	permitted := hits[:0]
	for _, hit := range hits {
		if key, ok := material.UnitOf(hit); ok && key.BaseURL == policy.baseURL &&
			(policy.allowedCourses == nil || allowed[key.CourseID]) && !excluded[key.CourseID] {
			permitted = append(permitted, hit)
		}
	}
	return permitted
}

// candidatesFromHits turns rows into results and drops those that the user may
// not see or that say nothing. It reads the names of the units, and for a slide
// the time at which it is shown in the video.
func (s *Service) candidatesFromHits(ctx context.Context, policy visibilityPolicy, segments, transcripts []vector.Hit) ([]searchCandidate, error) {
	allUnits := material.UnitsOf(policy.baseURL, segments, transcripts)
	pages := make(map[material.PageKey]bool)
	for _, hit := range segments {
		key, ok := material.UnitOf(hit)
		page := material.DisplayPage(hit.Properties)
		if ok && key.BaseURL == policy.baseURL && page != nil && *page > 0 {
			pages[material.PageKey{Unit: key, Page: *page}] = true
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	var units map[material.UnitKey]vector.Hit
	var spokenHits []vector.Hit
	var slides map[material.PageKey][]vector.Hit
	group.Go(func() error {
		rows, err := s.unitRowsByKey(fetchCtx, policy.baseURL, allUnits, material.UnitLabelProperties)
		units = rows
		return err
	})
	if len(pages) != 0 {
		unitsWithSlides, numbers := material.UnitsAndPages(pages)
		group.Go(func() error {
			rows, err := s.db.Search(fetchCtx, vector.LectureTranscriptions, vector.Query{
				Filter:     vector.And(s.unitsFilter(vector.LectureTranscriptions, policy.baseURL, unitsWithSlides), vector.ContainsAny("page_number", numbers)),
				Properties: append([]string{"page_number", "segment_start_time"}, material.UnitKeyProperties...), Limit: maxSearchRows,
			})
			spokenHits = rows
			return err
		})
		group.Go(func() error {
			rows, err := s.slidesByDisplayPage(fetchCtx, policy.baseURL, pages)
			slides = rows
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	// A slide with a video gets the first moment at which it is explained. The
	// moment is left out if this part of the video is hidden.
	startTimes := make(map[material.PageKey]float64)
	for _, hit := range spokenHits {
		key, hasUnit := material.UnitOf(hit)
		page := material.Number(hit.Properties, "page_number")
		start, hasStart := hit.Properties["segment_start_time"].(float64)
		if !hasUnit || page == nil || !hasStart {
			continue
		}
		position := material.PageKey{Unit: key, Page: *page}
		unit, exists := units[key]
		if !pages[position] || !exists || !material.TranscriptionVisible(hit, unit, slides[position], policy.now) {
			continue
		}
		if previous, found := startTimes[position]; !found || start < previous {
			startTimes[position] = start
		}
	}
	candidates := make([]searchCandidate, 0, len(segments)+len(transcripts))
	for _, hit := range segments {
		key, _ := material.UnitOf(hit)
		unit, found := units[key]
		page := material.Number(hit.Properties, "page_number")
		snippet := material.Text(hit.Properties, "segment_summary")
		if !found || !policy.permitsUnit(unit, key) || !material.SlideVisible(hit, policy.now) ||
			page == nil || *page < 0 || !isUsableSnippet(snippet) {
			continue
		}
		location := api.LectureUnitInfo{
			SourceType: "lecture_unit_slide", PageNumber: *page, DisplayMeta: api.Ptr(fmt.Sprintf("p. %d", *page)),
			QueryParams: map[string]any{"unit": key.LectureUnitID, "page": *page},
		}
		if display := material.DisplayPage(hit.Properties); display != nil {
			if start, ok := startTimes[material.PageKey{Unit: key, Page: *display}]; ok {
				location.SourceType = "lecture_unit_slide_video"
				location.QueryParams["timestamp"] = start
				location.DisplayMeta = api.Ptr(fmt.Sprintf("p. %d · %s", *page, formatVideoPosition(start)))
			}
		}
		candidates = append(candidates, searchCandidate{score: hit.Score, unit: key, lecture: lectureResult(key, unit, location, snippet)})
	}
	for _, hit := range transcripts {
		key, _ := material.UnitOf(hit)
		unit, found := units[key]
		page := material.Number(hit.Properties, "page_number")
		start, hasStart := hit.Properties["segment_start_time"].(float64)
		snippet := material.Text(hit.Properties, "segment_summary")
		if snippet == "" {
			snippet = material.Text(hit.Properties, "segment_text")
		}
		if !found || !policy.permitsUnit(unit, key) || !hasStart || page == nil || *page != -1 || !isUsableSnippet(snippet) {
			continue
		}
		location := api.LectureUnitInfo{
			SourceType: "lecture_unit_video", PageNumber: -1, DisplayMeta: api.Ptr(formatVideoPosition(start)),
			QueryParams: map[string]any{"unit": key.LectureUnitID, "timestamp": start},
		}
		candidates = append(candidates, searchCandidate{score: hit.Score, unit: key, lecture: lectureResult(key, unit, location, snippet)})
	}
	sortCandidates(candidates)
	return candidates, nil
}

// lectureResult builds a result in the form that Artemis expects.
func lectureResult(key material.UnitKey, unit vector.Hit, location api.LectureUnitInfo, snippet string) *api.LectureSearchResultDTO {
	metadata := unit.Properties
	lectureName := material.Text(metadata, "lecture_name")
	unitName, hasUnitName := metadata["lecture_unit_name"].(string)
	if !hasUnitName {
		unitName = lectureName
	}
	location.Id = key.LectureUnitID
	location.Name = unitName
	location.Link = fmt.Sprintf("/courses/%d/lectures/%d", key.CourseID, key.LectureID)
	return &api.LectureSearchResultDTO{
		Course:      api.CourseInfo{Id: key.CourseID, Name: material.Text(metadata, "course_name")},
		Lecture:     api.LectureInfo{Id: key.LectureID, Name: lectureName},
		LectureUnit: location,
		Snippet:     snippet,
	}
}

// isUsableSnippet reports whether a text says something about the topic.
func isUsableSnippet(snippet string) bool {
	snippet = strings.TrimSpace(snippet)
	return snippet != "" && !uselessSummary.MatchString(snippet)
}

// formatVideoPosition returns seconds as minutes and seconds, for example
// "3:07".
func formatVideoPosition(seconds float64) string {
	return fmt.Sprintf("%d:%02d", int(seconds)/60, int(seconds)%60)
}
