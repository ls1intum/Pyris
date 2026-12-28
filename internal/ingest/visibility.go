package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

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
	key := courseindex.Owner{BaseURL: dto.BaseUrl, CourseID: dto.CourseId, LectureID: dto.LectureId, UnitID: dto.LectureUnitId}
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return false, err
	}
	defer release()

	units, err := s.index().AllOwned(ctx, vector.LectureUnits, key, vector.Filter{}, []string{"release_date", "slide_visibility"})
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
			if courseindex.SameDate(unit.Properties["release_date"], dto.ReleaseDate) && sameVisibility(original[i], combined) {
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

func (s *Service) visibilityPatches(ctx context.Context, key courseindex.Owner, changes slideVisibility) ([]visibilityPatch, error) {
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
		rows, capped, err := s.index().Owned(ctx, collection, key, vector.ContainsAny("page_number", pages), s.index().RowLimit(), properties...)
		if err != nil {
			return nil, err
		}
		if capped {
			rows = nil
			for _, page := range pages {
				pageRows, err := s.index().AllOwned(ctx, collection, key, vector.Equal("page_number", page), properties)
				if err != nil {
					return nil, err
				}
				rows = append(rows, pageRows...)
			}
		}
		for _, row := range rows {
			page, _ := row.Properties["page_number"].(int)
			if wanted, changed := changes[page]; changed && !courseindex.SameDate(row.Properties["hidden_until"], wanted) {
				patches = append(patches, visibilityPatch{collection, row.ID, wanted})
			}
		}
	}
	return patches, nil
}
