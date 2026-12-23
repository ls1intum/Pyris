package search

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/cases"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	globalPipeline     = "global_search_pipeline"
	globalLaneDepth    = 25
	globalCandidateMax = 60
	entityMax          = 25
	pointerMax         = 3
)

var (
	lowInfo     = regexp.MustCompile(`(?i)^(?:there is no content|no spoken content|solely of repeated|single (?:word|phrase|character|letter)\s*:)`)
	foldSnippet = cases.Fold()
)

type visibilityPolicy struct {
	baseURL      string
	now          time.Time
	unrestricted bool
	staff        map[int]bool
	allowed      []int
	excluded     []int
}

func newVisibility(baseURL string, access *api.AccessContext, included, excluded *[]int) (visibilityPolicy, error) {
	if strings.TrimSpace(baseURL) == "" {
		return visibilityPolicy{}, errors.New("artemisBaseUrl must not be blank")
	}
	p := visibilityPolicy{baseURL: baseURL, now: time.Now(), excluded: api.Value(excluded)}
	if included != nil {
		p.allowed = slices.Clone(*included)
		if p.allowed == nil {
			p.allowed = []int{}
		}
	}
	if access == nil {
		return p, nil
	}
	if access.Now != nil {
		p.now = *access.Now
	}
	p.unrestricted = api.Value(access.Unrestricted)
	p.staff = intSet(api.Value(access.StaffCourseIds))
	if !p.unrestricted {
		permitted := api.Value(access.CourseIds)
		p.allowed = make([]int, 0)
		if included == nil {
			p.allowed = append(p.allowed, permitted...)
		} else {
			permittedSet := intSet(permitted)
			for _, id := range *included {
				if permittedSet[id] {
					p.allowed = append(p.allowed, id)
				}
			}
		}
	}
	return p, nil
}

func intSet(values []int) map[int]bool {
	set := make(map[int]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func (p visibilityPolicy) noCourses() bool {
	if p.allowed == nil {
		return false
	}
	excluded := intSet(p.excluded)
	for _, id := range p.allowed {
		if !excluded[id] {
			return false
		}
	}
	return true
}

func (p visibilityPolicy) permitsRelease(unit vector.Hit, key unitKey) bool {
	return key.baseURL == p.baseURL && (p.unrestricted || p.staff[key.courseID] || unitReleased(unit, p.now))
}

type globalQuery struct {
	query            string
	limit            int
	local, forAnswer bool
	policy           visibilityPolicy
	entities         []entitySource
	onRanking        func()
}

type searchCandidate struct {
	score   float64
	unit    unitKey
	lecture *api.LectureSearchResultDTO
	entity  *entitySource
}

func (c searchCandidate) snippet() string {
	if c.entity != nil {
		return c.entity.Snippet
	}
	return c.lecture.Snippet
}

func (s *Service) Lectures(ctx context.Context, dto api.LectureSearchRequestDTO) ([]api.LectureSearchResultDTO, error) {
	policy, err := newVisibility(dto.ArtemisBaseUrl, dto.AccessContext, dto.CourseIds, dto.ExcludeCourseIds)
	if err != nil {
		return nil, err
	}
	query := globalQuery{query: dto.Query, limit: 10, policy: policy, local: api.Value(dto.Selection) == api.LOCALAI}
	if dto.Limit != nil {
		query.limit = *dto.Limit
	}
	hits, err := s.globalCandidates(ctx, query)
	if err != nil {
		return nil, err
	}
	result := make([]api.LectureSearchResultDTO, 0, len(hits))
	for _, hit := range hits {
		if hit.lecture != nil {
			result = append(result, *hit.lecture)
		}
	}
	return result, nil
}

func (s *Service) globalCandidates(ctx context.Context, q globalQuery) ([]searchCandidate, error) {
	if q.policy.noCourses() && len(q.entities) == 0 {
		return nil, nil
	}
	keywordOnly := q.local && s.cfg.LocalGlobalKeywordOnly()
	var embedding []float32
	if !q.policy.noCourses() && !keywordOnly {
		var err error
		embedding, err = s.embedQuery(ctx, llm.Role{Pipeline: globalPipeline, Name: "embedding", Local: q.local}, q.query, true)
		if err != nil {
			return nil, err
		}
	}
	alphas := []float64{.75}
	if keywordOnly {
		alphas = []float64{0}
	} else if q.forAnswer {
		alphas = []float64{.5, .1}
	}
	entities := dedupeSemesterTwins(q.entities, q.query)
	entities = entities[:min(len(entities), entityMax)]
	entityPool := make([]searchCandidate, len(entities))
	for i := range entities {
		entityPool[i] = searchCandidate{entity: &entities[i]}
	}
	for _, alpha := range alphas {
		start := time.Now()
		var recalled []searchCandidate
		if !q.policy.noCourses() {
			var err error
			recalled, err = s.recallVisible(ctx, q, vector.Hybrid{Query: q.query, Vector: embedding, Alpha: alpha})
			if err != nil {
				return nil, err
			}
		}
		if q.onRanking != nil {
			q.onRanking()
		}
		selected := s.rankGlobal(ctx, q, recalled, entityPool)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if q.forAnswer && s.cfg.GlobalSearchExpandUnits {
			var err error
			selected, err = s.expandGlobal(ctx, q.policy, selected)
			if err != nil {
				return nil, err
			}
		}
		slog.InfoContext(ctx, "Global search retrieval", "recall", len(recalled), "entities", len(entityPool), "selected", len(selected), "duration", time.Since(start), "alpha", alpha)
		if len(selected) > 0 {
			return selected, nil
		}
	}
	return nil, nil
}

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
			Properties: segmentProperties, Limit: depth, Autocut: auto, Hybrid: hybrid,
		})
		segments = rows
		return err
	})
	group.Go(func() error {
		rows, err := s.db.Search(searchCtx, vector.LectureTranscriptions, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureTranscriptions, p.baseURL), courseFilter, vector.Equal("page_number", -1)),
			Properties: transcriptionProperties, Limit: depth, Autocut: auto, Hybrid: hybrid,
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
		if key, ok := unitFor(hit); ok && key.baseURL == p.baseURL &&
			(p.allowed == nil || allowed[key.courseID]) && !excluded[key.courseID] {
			owned = append(owned, hit)
		}
	}
	return owned
}

func (s *Service) mapGlobalHits(ctx context.Context, p visibilityPolicy, segments, transcripts []vector.Hit) ([]searchCandidate, error) {
	allUnits := collectUnitKeys(p.baseURL, segments, transcripts)
	pages := make(map[pageKey]bool)
	for _, hit := range segments {
		key, ok := unitFor(hit)
		page := displayPage(hit.Properties)
		if ok && key.baseURL == p.baseURL && page != nil && *page > 0 {
			pages[pageKey{key, *page}] = true
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	var units map[unitKey]vector.Hit
	var syncHits []vector.Hit
	var slides map[pageKey][]vector.Hit
	group.Go(func() error {
		rows, err := s.unitMetadata(fetchCtx, p.baseURL, allUnits, globalUnitProperties)
		units = rows
		return err
	})
	if len(pages) != 0 {
		syncUnits, numbers := splitPages(pages)
		group.Go(func() error {
			rows, err := s.db.Search(fetchCtx, vector.LectureTranscriptions, vector.Query{
				Filter:     vector.And(s.keysFilter(vector.LectureTranscriptions, p.baseURL, syncUnits), vector.ContainsAny("page_number", numbers)),
				Properties: append([]string{"page_number", "segment_start_time"}, unitKeys...), Limit: retrievalCeiling,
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
	startByDisplay := make(map[pageKey]float64)
	for _, hit := range syncHits {
		key, owned := unitFor(hit)
		page := getInt(hit.Properties, "page_number")
		start, hasStart := hit.Properties["segment_start_time"].(float64)
		if !owned || page == nil || !hasStart {
			continue
		}
		position := pageKey{key, *page}
		unit, exists := units[key]
		if !pages[position] || !exists || !transcriptionVisible(hit, unit, slides[position], p.now) {
			continue
		}
		if previous, found := startByDisplay[position]; !found || start < previous {
			startByDisplay[position] = start
		}
	}
	mapped := make([]searchCandidate, 0, len(segments)+len(transcripts))
	for _, hit := range segments {
		key, _ := unitFor(hit)
		unit, found := units[key]
		page := getInt(hit.Properties, "page_number")
		snippet := getString(hit.Properties, "segment_summary")
		if !found || !p.permitsRelease(unit, key) || !slideVisible(hit, p.now) ||
			page == nil || *page < 0 || !usableSnippet(snippet) {
			continue
		}
		location := api.LectureUnitInfo{
			SourceType: "lecture_unit_slide", PageNumber: *page, DisplayMeta: api.Ptr(fmt.Sprintf("p. %d", *page)),
			QueryParams: map[string]any{"unit": key.unitID, "page": *page},
		}
		if display := displayPage(hit.Properties); display != nil {
			if start, ok := startByDisplay[pageKey{key, *display}]; ok {
				location.SourceType = "lecture_unit_slide_video"
				location.QueryParams["timestamp"] = start
				location.DisplayMeta = api.Ptr(fmt.Sprintf("p. %d · %s", *page, videoPosition(start)))
			}
		}
		mapped = append(mapped, searchCandidate{score: hit.Score, unit: key, lecture: materialResult(key, unit, location, snippet)})
	}
	for _, hit := range transcripts {
		key, _ := unitFor(hit)
		unit, found := units[key]
		page := getInt(hit.Properties, "page_number")
		start, hasStart := hit.Properties["segment_start_time"].(float64)
		snippet := getString(hit.Properties, "segment_summary")
		if snippet == "" {
			snippet = getString(hit.Properties, "segment_text")
		}
		if !found || !p.permitsRelease(unit, key) || !hasStart || page == nil || *page != -1 || !usableSnippet(snippet) {
			continue
		}
		location := api.LectureUnitInfo{
			SourceType: "lecture_unit_video", PageNumber: -1, DisplayMeta: api.Ptr(videoPosition(start)),
			QueryParams: map[string]any{"unit": key.unitID, "timestamp": start},
		}
		mapped = append(mapped, searchCandidate{score: hit.Score, unit: key, lecture: materialResult(key, unit, location, snippet)})
	}
	sortCandidates(mapped)
	return mapped, nil
}

func materialResult(key unitKey, unit vector.Hit, location api.LectureUnitInfo, snippet string) *api.LectureSearchResultDTO {
	metadata := unit.Properties
	lectureName := getString(metadata, "lecture_name")
	unitName, hasUnitName := metadata["lecture_unit_name"].(string)
	if !hasUnitName {
		unitName = lectureName
	}
	location.Id = key.unitID
	location.Name = unitName
	location.Link = fmt.Sprintf("/courses/%d/lectures/%d", key.courseID, key.lectureID)
	return &api.LectureSearchResultDTO{
		Course:      api.CourseInfo{Id: key.courseID, Name: getString(metadata, "course_name")},
		Lecture:     api.LectureInfo{Id: key.lectureID, Name: lectureName},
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

func sortCandidates(items []searchCandidate) {
	slices.SortStableFunc(items, func(a, b searchCandidate) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
}

func prefixChars(text string, limit int) string {
	// Match the Python character limit without allocating a rune slice.
	for i := range text {
		if limit == 0 {
			return text[:i]
		}
		limit--
	}
	return text
}

func snippetKey(c searchCandidate) string {
	return strings.TrimSpace(foldSnippet.String(prefixChars(c.snippet(), 100)))
}

func dedupeSnippets(scored []searchCandidate) []searchCandidate {
	seen := make(map[string]bool, len(scored))
	deduped := scored[:0]
	for _, candidate := range scored {
		key := snippetKey(candidate)
		if !seen[key] {
			seen[key] = true
			deduped = append(deduped, candidate)
		}
	}
	return deduped
}
