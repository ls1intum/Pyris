package search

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

const globalLaneDepth = 25

var lowInfo = regexp.MustCompile(`(?i)^(?:there is no content|no spoken content|solely of repeated|single (?:word|phrase|character|letter)\s*:)`)

func (s *Service) recallVisible(ctx context.Context, q globalQuery, hybrid vector.Hybrid) ([]searchCandidate, error) {
	depth := max(q.limit, globalLaneDepth)
	cut := q.forAnswer
	allowed, excluded := intSet(q.policy.allowed), intSet(q.policy.excluded)
	for {
		segments, transcripts, err := s.hybridLanes(ctx, q.policy, &hybrid, depth, cut)
		if err != nil {
			return nil, err
		}
		segmentsExhausted := !cut && len(segments) < depth
		transcriptsExhausted := !cut && len(transcripts) < depth
		segments = ownedGlobalHits(segments, q.policy, allowed, excluded)
		transcripts = ownedGlobalHits(transcripts, q.policy, allowed, excluded)
		mapped, err := s.mapGlobalHits(ctx, q.policy, segments, transcripts)
		if err != nil {
			return nil, err
		}
		deduped := dedupeSnippets(mapped)
		slides, videos := 0, 0
		for _, candidate := range deduped {
			if candidate.lecture.LectureUnit.SourceType == "lecture_unit_video" {
				videos++
			} else {
				slides++
			}
		}
		if len(deduped) >= q.limit && (segmentsExhausted || slides >= q.limit) &&
			(transcriptsExhausted || videos >= q.limit) {
			return deduped, nil
		}
		if cut {
			// A short autocut result is not proof the lane is exhausted.
			cut = false
			continue
		}
		if segmentsExhausted && transcriptsExhausted || depth >= s.cfg.GlobalSearchLaneDepthMax {
			return deduped, nil
		}
		depth = min(depth*2, s.cfg.GlobalSearchLaneDepthMax)
	}
}

func (s *Service) hybridLanes(ctx context.Context, p visibilityPolicy, hybrid *vector.Hybrid, depth int, cut bool) ([]vector.Hit, []vector.Hit, error) {
	var courseFilter vector.Filter
	if len(p.allowed) > 0 {
		courseFilter = vector.ContainsAny("course_id", p.allowed)
	}
	if len(p.excluded) > 0 {
		courseFilter = vector.And(courseFilter, vector.ContainsNone("course_id", p.excluded))
	}
	auto := 0
	if cut {
		auto = 2
	}
	group, searchCtx := guard.WithContext(ctx)
	var segments, transcripts []vector.Hit
	group.Go(func() error {
		rows, err := s.db.Search(searchCtx, vector.LectureUnitSegments, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureUnitSegments, p.baseURL), courseFilter),
			Properties: material.SegmentProperties, Limit: depth, Autocut: auto, Hybrid: hybrid,
		})
		segments = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.db.Search(searchCtx, vector.LectureTranscriptions, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureTranscriptions, p.baseURL), courseFilter, vector.Equal("page_number", -1)),
			Properties: material.TranscriptionProperties, Limit: depth, Autocut: auto, Hybrid: hybrid,
		})
		transcripts = rows
		return err
	})
	err := group.Wait()
	return segments, transcripts, err
}

func ownedGlobalHits(hits []vector.Hit, p visibilityPolicy, allowed, excluded map[int]bool) []vector.Hit {
	owned := hits[:0]
	for _, hit := range hits {
		if key, ok := material.UnitOf(hit); ok && key.BaseURL == p.baseURL &&
			(p.allowed == nil || allowed[key.CourseID]) && !excluded[key.CourseID] {
			owned = append(owned, hit)
		}
	}
	return owned
}

func (s *Service) mapGlobalHits(ctx context.Context, p visibilityPolicy, segments, transcripts []vector.Hit) ([]searchCandidate, error) {
	allUnits := material.UnitsOf(p.baseURL, segments, transcripts)
	pages := make(map[material.PageKey]bool)
	for _, hit := range segments {
		key, ok := material.UnitOf(hit)
		page := material.DisplayPage(hit.Properties)
		if ok && key.BaseURL == p.baseURL && page != nil && *page > 0 {
			pages[material.PageKey{Unit: key, Page: *page}] = true
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	var units map[material.UnitKey]vector.Hit
	var syncHits []vector.Hit
	var slides map[material.PageKey][]vector.Hit
	group.Go(func() error {
		rows, err := s.unitMetadata(fetchCtx, p.baseURL, allUnits, material.UnitLabelProperties)
		units = rows
		return err
	})
	if len(pages) != 0 {
		syncUnits, numbers := material.UnitsAndPages(pages)
		group.Go(func() error {
			rows, err := s.db.Search(fetchCtx, vector.LectureTranscriptions, vector.Query{
				Filter:     vector.And(s.keysFilter(vector.LectureTranscriptions, p.baseURL, syncUnits), vector.ContainsAny("page_number", numbers)),
				Properties: append([]string{"page_number", "segment_start_time"}, material.UnitKeyProperties...), Limit: retrievalCeiling,
			})
			syncHits = rows
			return err
		})
		group.Go(func() error {
			rows, err := s.slidesByDisplayPage(fetchCtx, p.baseURL, pages)
			slides = rows
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	startByDisplay := make(map[material.PageKey]float64)
	for _, hit := range syncHits {
		key, owned := material.UnitOf(hit)
		page := material.Number(hit.Properties, "page_number")
		start, hasStart := hit.Properties["segment_start_time"].(float64)
		if !owned || page == nil || !hasStart {
			continue
		}
		position := material.PageKey{Unit: key, Page: *page}
		unit, exists := units[key]
		if !pages[position] || !exists || !material.TranscriptionVisible(hit, unit, slides[position], p.now) {
			continue
		}
		if previous, found := startByDisplay[position]; !found || start < previous {
			startByDisplay[position] = start
		}
	}
	mapped := make([]searchCandidate, 0, len(segments)+len(transcripts))
	for _, hit := range segments {
		key, _ := material.UnitOf(hit)
		unit, found := units[key]
		page := material.Number(hit.Properties, "page_number")
		snippet := material.Text(hit.Properties, "segment_summary")
		if !found || !p.permitsRelease(unit, key) || !material.SlideVisible(hit, p.now) ||
			page == nil || *page < 0 || !usableSnippet(snippet) {
			continue
		}
		location := api.LectureUnitInfo{
			SourceType: "lecture_unit_slide", PageNumber: *page, DisplayMeta: api.Ptr(fmt.Sprintf("p. %d", *page)),
			QueryParams: map[string]any{"unit": key.LectureUnitID, "page": *page},
		}
		if display := material.DisplayPage(hit.Properties); display != nil {
			if start, ok := startByDisplay[material.PageKey{Unit: key, Page: *display}]; ok {
				location.SourceType = "lecture_unit_slide_video"
				location.QueryParams["timestamp"] = start
				location.DisplayMeta = api.Ptr(fmt.Sprintf("p. %d · %s", *page, videoPosition(start)))
			}
		}
		mapped = append(mapped, searchCandidate{score: hit.Score, unit: key, lecture: materialResult(key, unit, location, snippet)})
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
		if !found || !p.permitsRelease(unit, key) || !hasStart || page == nil || *page != -1 || !usableSnippet(snippet) {
			continue
		}
		location := api.LectureUnitInfo{
			SourceType: "lecture_unit_video", PageNumber: -1, DisplayMeta: api.Ptr(videoPosition(start)),
			QueryParams: map[string]any{"unit": key.LectureUnitID, "timestamp": start},
		}
		mapped = append(mapped, searchCandidate{score: hit.Score, unit: key, lecture: materialResult(key, unit, location, snippet)})
	}
	sortCandidates(mapped)
	return mapped, nil
}

func materialResult(key material.UnitKey, unit vector.Hit, location api.LectureUnitInfo, snippet string) *api.LectureSearchResultDTO {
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

func usableSnippet(snippet string) bool {
	snippet = strings.TrimSpace(snippet)
	return snippet != "" && !lowInfo.MatchString(snippet)
}

func videoPosition(seconds float64) string {
	return fmt.Sprintf("%d:%02d", int(seconds)/60, int(seconds)%60)
}
