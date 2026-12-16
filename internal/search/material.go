package search

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/vector"
)

type Passage struct {
	UUID, BaseURL, CourseName, CourseDescription, CourseLanguage string
	LectureName, LectureUnitName, LectureUnitLink, VideoLink     string
	Text, Summary, Language                                      string
	CourseID, LectureID, LectureUnitID                           int
	PageNumber, DisplayPageNumber                                *int
	SegmentStartTime, SegmentEndTime                             float64
}

type LectureContent struct {
	Segments, Transcriptions, PageChunks []Passage
}

type ContextPage struct {
	LectureUnitID int
	Page          int
}

type ContextTimestamp struct {
	LectureUnitID int
	Timestamp     float64
}

func MergeLectureContent(previous, current LectureContent) LectureContent {
	return LectureContent{
		Segments:       mergePassages(previous.Segments, current.Segments),
		Transcriptions: mergePassages(previous.Transcriptions, current.Transcriptions),
		PageChunks:     mergePassages(previous.PageChunks, current.PageChunks),
	}
}

func mergePassages(first, second []Passage) []Passage {
	merged := make([]Passage, 0, len(first)+len(second))
	seen := make(map[string]bool, cap(merged))
	for _, list := range [][]Passage{first, second} {
		for _, passage := range list {
			if !seen[passage.UUID] {
				seen[passage.UUID] = true
				merged = append(merged, passage)
			}
		}
	}
	return merged
}

var (
	unitKeys       = []string{"base_url", "course_id", "lecture_id", "lecture_unit_id"}
	unitProperties = slices.Concat(unitKeys, []string{
		"course_name", "course_description", "course_language",
		"lecture_name", "lecture_unit_name", "lecture_unit_link", "video_link",
		"release_date", "slide_visibility",
	})
	globalUnitProperties = slices.Concat(unitKeys, []string{
		"course_name", "lecture_name", "lecture_unit_name", "release_date", "slide_visibility",
	})
	slideVisibilityProperties = slices.Concat(unitKeys, []string{"page_number", "display_page_number", "hidden_until"})
	slideProperties           = slices.Concat(slideVisibilityProperties, []string{"page_text_content", "course_language"})
	segmentProperties         = slices.Concat(slideVisibilityProperties, []string{"segment_summary"})
	transcriptionProperties   = slices.Concat(unitKeys, []string{
		"segment_text", "segment_summary", "segment_start_time", "segment_end_time", "language", "page_number",
	})
)

// Include every part of the Artemis identity in the join, even when a query
// already has an instance and unit ID filter.
type unitKey struct {
	baseURL                     string
	courseID, lectureID, unitID int
}

type pageKey struct {
	unit unitKey
	page int
}

func unitFor(hit vector.Hit) (unitKey, bool) {
	props := hit.Properties
	owner, hasOwner := props["base_url"].(string)
	course, hasCourse := props["course_id"].(int)
	lecture, hasLecture := props["lecture_id"].(int)
	unit, hasUnit := props["lecture_unit_id"].(int)
	return unitKey{owner, course, lecture, unit}, hasOwner && hasCourse && hasLecture && hasUnit
}

func getString(props map[string]any, field string) string {
	value, _ := props[field].(string)
	return value
}

func getInt(props map[string]any, field string) *int {
	if value, ok := props[field].(int); ok {
		return &value
	}
	return nil
}

func displayPage(props map[string]any) *int {
	if displayed := getInt(props, "display_page_number"); displayed != nil {
		return displayed
	}
	return getInt(props, "page_number")
}

func visibleAt(raw any, now time.Time) bool {
	if raw == nil {
		return true
	}
	switch value := raw.(type) {
	case time.Time:
		return !value.After(now)
	case string:
		for _, format := range []string{
			time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", time.DateOnly,
		} {
			if when, err := time.Parse(format, value); err == nil {
				return !when.After(now)
			}
		}
	}
	return false
}

func unitReleased(hit vector.Hit, now time.Time) bool {
	return visibleAt(hit.Properties["release_date"], now)
}

func slideVisible(hit vector.Hit, now time.Time) bool {
	return visibleAt(hit.Properties["hidden_until"], now)
}

func transcriptionVisible(hit, unit vector.Hit, slides []vector.Hit, now time.Time) bool {
	page := getInt(hit.Properties, "page_number")
	if page == nil {
		return false
	}
	if *page <= 0 {
		return true
	}
	if len(slides) > 0 {
		for _, slide := range slides {
			if !slideVisible(slide, now) {
				return false
			}
		}
		return true
	}
	raw := unit.Properties["slide_visibility"]
	if raw == nil {
		return true
	}
	var snapshot map[string]any
	text, ok := raw.(string)
	if !ok || json.Unmarshal([]byte(text), &snapshot) != nil || snapshot == nil {
		return false
	}
	for _, hiddenUntil := range snapshot {
		if !visibleAt(hiddenUntil, now) {
			return false
		}
	}
	return true
}

func collectUnitKeys(baseURL string, lists ...[]vector.Hit) map[unitKey]bool {
	keys := make(map[unitKey]bool)
	for _, list := range lists {
		for _, hit := range list {
			if key, ok := unitFor(hit); ok && key.baseURL == baseURL {
				keys[key] = true
			}
		}
	}
	return keys
}

func (s *Service) keysFilter(collection, baseURL string, keys map[unitKey]bool) vector.Filter {
	return vector.And(s.db.InstanceFilter(collection, baseURL),
		vector.ContainsAny("lecture_unit_id", unitIDs(keys)))
}

func unitIDs(keys map[unitKey]bool) []int {
	ids := make(map[int]struct{})
	for key := range keys {
		ids[key.unitID] = struct{}{}
	}
	return slices.Sorted(maps.Keys(ids))
}

func (s *Service) unitMetadata(ctx context.Context, baseURL string, keys map[unitKey]bool, properties []string) (map[unitKey]vector.Hit, error) {
	metadata := make(map[unitKey]vector.Hit, len(keys))
	// Legacy word-tokenized instance fields may match extra rows. Read beyond
	// the expected one row per key without exceeding Weaviate's row ceiling.
	for batch := range slices.Chunk(unitIDs(keys), retrievalCeiling/10) {
		rows, err := s.db.Search(ctx, vector.LectureUnits, vector.Query{
			Filter:     vector.And(s.db.InstanceFilter(vector.LectureUnits, baseURL), vector.ContainsAny("lecture_unit_id", batch)),
			Properties: properties, Limit: max(100, len(batch)*10),
		})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if key, ok := unitFor(row); ok && keys[key] {
				metadata[key] = row
			}
		}
	}
	return metadata, nil
}

func splitPages(positions map[pageKey]bool) (map[unitKey]bool, []int) {
	units := make(map[unitKey]bool)
	numbers := make(map[int]struct{})
	for position := range positions {
		units[position.unit] = true
		numbers[position.page] = struct{}{}
	}
	return units, slices.Sorted(maps.Keys(numbers))
}

func (s *Service) slidesByDisplayPage(ctx context.Context, baseURL string, positions map[pageKey]bool) (map[pageKey][]vector.Hit, error) {
	result := make(map[pageKey][]vector.Hit)
	if len(positions) == 0 {
		return result, nil
	}
	units, numbers := splitPages(positions)
	rows, err := s.db.Search(ctx, vector.Lectures, vector.Query{
		Filter: vector.And(s.keysFilter(vector.Lectures, baseURL, units), vector.Or(
			vector.ContainsAny("display_page_number", numbers), vector.ContainsAny("page_number", numbers),
		)),
		Properties: slideVisibilityProperties, Limit: retrievalCeiling,
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		unit, ok := unitFor(row)
		page := displayPage(row.Properties)
		if ok && page != nil && getInt(row.Properties, "page_number") != nil {
			if key := (pageKey{unit, *page}); positions[key] {
				result[key] = append(result[key], row)
			}
		}
	}
	return result, nil
}

func passageFromHit(hit, unit vector.Hit, key unitKey, collection string) Passage {
	meta, content := unit.Properties, hit.Properties
	p := Passage{
		UUID: hit.ID, BaseURL: key.baseURL, CourseID: key.courseID, LectureID: key.lectureID, LectureUnitID: key.unitID,
		CourseName: getString(meta, "course_name"), CourseDescription: getString(meta, "course_description"),
		CourseLanguage: getString(meta, "course_language"), LectureName: getString(meta, "lecture_name"),
		LectureUnitName: getString(meta, "lecture_unit_name"), LectureUnitLink: getString(meta, "lecture_unit_link"),
		VideoLink: getString(meta, "video_link"), PageNumber: getInt(content, "page_number"), DisplayPageNumber: displayPage(content),
		Summary: getString(content, "segment_summary"),
	}
	switch collection {
	case vector.Lectures:
		p.Text = getString(content, "page_text_content")
		if language := getString(content, "course_language"); language != "" {
			p.CourseLanguage = language
		}
	case vector.LectureTranscriptions:
		p.Text = getString(content, "segment_text")
		p.Language = getString(content, "language")
		p.SegmentStartTime, _ = content["segment_start_time"].(float64)
		p.SegmentEndTime, _ = content["segment_end_time"].(float64)
	}
	return p
}
