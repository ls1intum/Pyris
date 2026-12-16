package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/vector"
)

func metadata(courseName, courseDescription, lectureName, unitName, unitLink, videoLink *string) map[string]any {
	return map[string]any{
		"course_name": api.Value(courseName), "course_description": api.Value(courseDescription),
		"lecture_name": api.Value(lectureName), "lecture_unit_name": api.Value(unitName),
		"lecture_unit_link": api.Value(unitLink), "video_link": api.Value(videoLink),
	}
}

var metadataFields = []string{
	"course_name", "course_description", "lecture_name", "lecture_unit_name", "lecture_unit_link", "video_link",
}

func (s *Service) Metadata(ctx context.Context, dto api.LectureUnitMetadataUpdateDTO) (bool, error) {
	ctx = vector.WithRetry(ctx)
	if err := s.db.Ensure(ctx); err != nil {
		return false, err
	}
	key := identity{baseURL: dto.BaseUrl, courseID: dto.CourseId, lectureID: dto.LectureId, unitID: dto.LectureUnitId}
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return false, err
	}
	defer release()

	units, err := s.mutationRows(ctx, vector.LectureUnits, key, vector.Filter{}, metadataFields)
	if err != nil {
		return false, err
	}
	properties := metadata(dto.CourseName, dto.CourseDescription, dto.LectureName, dto.LectureUnitName, dto.LectureUnitLink, dto.VideoLink)
	for _, unit := range units {
		diff := make(map[string]any)
		for field, wanted := range properties {
			if unit.Properties[field] != wanted {
				diff[field] = wanted
			}
		}
		if len(diff) > 0 {
			if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, diff); err != nil {
				return false, err
			}
		}
	}
	return len(units) > 0, nil
}

func (s *Service) mutationRows(ctx context.Context, collection string, key identity, extra vector.Filter, properties []string) ([]vector.Hit, error) {
	rows, capped, err := s.ownedRows(ctx, collection, key, extra, s.scanLimit(), properties...)
	if err == nil && capped {
		err = fmt.Errorf("%s mutation reached the unit row limit", collection)
	}
	return rows, err
}

type slideVisibility map[int]*time.Time

func decodeVisibility(raw any) (slideVisibility, error) {
	if raw == nil {
		return make(slideVisibility), nil
	}
	data, ok := raw.(string)
	if !ok {
		return nil, errors.New("stored slide visibility is not serialized JSON")
	}
	var result slideVisibility
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, fmt.Errorf("decode stored slide visibility: %w", err)
	}
	if result == nil {
		return nil, errors.New("stored slide visibility must be an object")
	}
	return result, nil
}

func sameDate(raw any, wanted *time.Time) bool {
	if raw == nil {
		return wanted == nil
	}
	s, ok := raw.(string)
	if !ok || wanted == nil {
		return false
	}
	parsed, err := time.Parse(time.RFC3339Nano, s)
	return err == nil && parsed.Equal(*wanted)
}

func sameVisibility(a, b slideVisibility) bool {
	if len(a) != len(b) {
		return false
	}
	for page, t := range a {
		u, ok := b[page]
		if !ok || (t == nil) != (u == nil) || (t != nil && !t.Equal(*u)) {
			return false
		}
	}
	return true
}

func (s *Service) Visibility(ctx context.Context, dto api.LectureUnitVisibilityUpdateDTO) (bool, error) {
	ctx = vector.WithRetry(ctx)
	if err := s.db.Ensure(ctx); err != nil {
		return false, err
	}
	key := identity{baseURL: dto.BaseUrl, courseID: dto.CourseId, lectureID: dto.LectureId, unitID: dto.LectureUnitId}
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return false, err
	}
	defer release()

	units, err := s.mutationRows(ctx, vector.LectureUnits, key, vector.Filter{}, []string{"release_date", "slide_visibility"})
	if err != nil || len(units) == 0 {
		return false, err
	}

	combined := make(slideVisibility)
	original := make([]slideVisibility, len(units))
	for i, unit := range units {
		snapshot, err := decodeVisibility(unit.Properties["slide_visibility"])
		if err != nil {
			return false, err
		}
		original[i] = snapshot
		for page, hiddenUntil := range snapshot {
			combined[page] = hiddenUntil
		}
	}
	changes := make(slideVisibility)
	for _, slide := range api.Value(dto.Slides) {
		changes[slide.SlideNumber] = slide.HiddenUntil
		combined[slide.SlideNumber] = slide.HiddenUntil
	}
	serialized, err := json.Marshal(combined)
	if err != nil {
		return false, err
	}
	patches, err := s.visibilityPatches(ctx, key, changes)
	if err != nil {
		return false, err
	}

	if len(patches) == 0 {
		// Also clears a deny left by an interrupted visibility update.
		for i, unit := range units {
			if sameDate(unit.Properties["release_date"], dto.ReleaseDate) && sameVisibility(original[i], combined) {
				continue
			}
			properties := map[string]any{"release_date": dto.ReleaseDate, "slide_visibility": string(serialized)}
			if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, properties); err != nil {
				return false, err
			}
		}
		return true, nil
	}

	// Keep students out of a partially updated unit if a write fails. A retry
	// compares the slide rows again and restores the requested release date.
	denied := time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)
	for _, unit := range units {
		properties := map[string]any{"release_date": denied, "slide_visibility": string(serialized)}
		if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, properties); err != nil {
			return false, err
		}
	}
	for _, patch := range patches {
		if err := s.db.Patch(ctx, patch.collection, patch.id, map[string]any{"hidden_until": patch.hiddenUntil}); err != nil {
			return false, err
		}
	}
	for _, unit := range units {
		if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, map[string]any{"release_date": dto.ReleaseDate}); err != nil {
			return false, err
		}
	}
	return true, nil
}

type visibilityPatch struct {
	collection, id string
	hiddenUntil    *time.Time
}

func (s *Service) visibilityPatches(ctx context.Context, key identity, changes slideVisibility) ([]visibilityPatch, error) {
	var patches []visibilityPatch
	if len(changes) == 0 {
		return patches, nil
	}
	pages := make([]int, 0, len(changes))
	for page := range changes {
		pages = append(pages, page)
	}
	properties := []string{"page_number", "hidden_until"}
	for _, collection := range []string{vector.Lectures, vector.LectureUnitSegments} {
		rows, capped, err := s.ownedRows(ctx, collection, key, vector.ContainsAny("page_number", pages), s.scanLimit(), properties...)
		if err != nil {
			return nil, err
		}
		if capped {
			rows = nil
			for _, page := range pages {
				pageRows, err := s.mutationRows(ctx, collection, key, vector.Equal("page_number", page), properties)
				if err != nil {
					return nil, err
				}
				rows = append(rows, pageRows...)
			}
		}
		for _, row := range rows {
			page, _ := row.Properties["page_number"].(int)
			if wanted, changed := changes[page]; changed && !sameDate(row.Properties["hidden_until"], wanted) {
				patches = append(patches, visibilityPatch{collection, row.ID, wanted})
			}
		}
	}
	return patches, nil
}

func (s *Service) LectureExists(ctx context.Context, baseURL string, courseID, lectureID, unitID int) (bool, error) {
	if err := s.db.Ensure(ctx); err != nil {
		return false, err
	}
	key := identity{baseURL: baseURL, courseID: courseID, lectureID: lectureID, unitID: unitID}
	rows, capped, err := s.ownedRows(ctx, vector.LectureUnits, key, vector.Filter{}, s.scanLimit())
	if err == nil && capped && len(rows) == 0 {
		err = fmt.Errorf("lecture unit %d lookup reached the row limit", unitID)
	}
	return len(rows) > 0, err
}

func (s *Service) DeleteLectures(ctx context.Context, dto api.LecturesDeletionExecutionDto, cb callback.Reporter) (callback.Fields, error) {
	cb.Progress(nil)
	ctx = vector.WithRetry(ctx)
	if err := s.db.Ensure(ctx); err != nil {
		return nil, stableFailure(ctx, purgeFailed, "Could not prepare the lecture index.", err)
	}
	var failures []error
	for _, unit := range dto.PyrisLectureUnits {
		key := lectureIdentity(dto.Settings.ArtemisBaseUrl, unit)
		release, err := s.locks.acquire(ctx, key)
		if err != nil {
			return nil, err
		}
		for _, collection := range []string{vector.Lectures, vector.LectureTranscriptions, vector.LectureUnitSegments, vector.LectureUnits} {
			if err := s.purge(ctx, collection, key, nil); err != nil {
				failures = append(failures, err)
			}
		}
		release()
	}
	if len(failures) > 0 {
		return nil, stableFailure(ctx, purgeFailed, "Could not remove all lecture content.", errors.Join(failures...))
	}
	return nil, nil
}
