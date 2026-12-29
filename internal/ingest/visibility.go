package ingest

// This file updates when a unit is released and which slides are hidden.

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

// slideVisibility contains until when each slide is hidden, by its position in
// the PDF. Nil means that a slide is visible. It is stored in the record as
// JSON, because a new PDF needs the dates before its rows exist.
type slideVisibility map[int]*time.Time

// decodeVisibility reads the stored dates. Nil means that there are none.
func decodeVisibility(stored any) (slideVisibility, error) {
	if stored == nil {
		return make(slideVisibility), nil
	}
	text, ok := stored.(string)
	if !ok {
		return nil, errors.New("stored slide visibility is not serialized JSON")
	}
	var result slideVisibility
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("decode stored slide visibility: %w", err)
	}
	if result == nil {
		return nil, errors.New("stored slide visibility must be an object")
	}
	return result, nil
}

// sameVisibility reports whether both contain the same slides and moments.
func sameVisibility(first, second slideVisibility) bool {
	if len(first) != len(second) {
		return false
	}
	for page, firstDate := range first {
		secondDate, ok := second[page]
		if !ok || (firstDate == nil) != (secondDate == nil) || (firstDate != nil && !firstDate.Equal(*secondDate)) {
			return false
		}
	}
	return true
}

// UpdateVisibility stores the release date and the dates of the slides in
// request. Other slides keep their dates. It returns false if the unit is not
// stored.
//
// Students do not find the unit while the dates of its slides change. After an
// error, it can stay hidden until the update is sent again.
func (s *Service) UpdateVisibility(ctx context.Context, request api.LectureUnitVisibilityUpdateDTO) (bool, error) {
	ctx = vector.WithRetryBudget(ctx)
	if err := s.db.EnsureSchema(ctx); err != nil {
		return false, err
	}
	owner := courseindex.Owner{BaseURL: request.BaseUrl, CourseID: request.CourseId, LectureID: request.LectureId, UnitID: request.LectureUnitId}
	release, err := s.locks.acquire(ctx, owner)
	if err != nil {
		return false, err
	}
	defer release()

	units, err := s.index().AllOwned(ctx, vector.LectureUnits, owner, vector.Filter{}, []string{"release_date", "slide_visibility"})
	if err != nil || len(units) == 0 {
		return false, err
	}

	combined := make(slideVisibility)
	storedVisibility := make([]slideVisibility, len(units))
	for i, unit := range units {
		visibility, err := decodeVisibility(unit.Properties["slide_visibility"])
		if err != nil {
			return false, err
		}
		storedVisibility[i] = visibility
		for page, hiddenUntil := range visibility {
			combined[page] = hiddenUntil
		}
	}
	changes := make(slideVisibility)
	for _, slide := range api.Value(request.Slides) {
		changes[slide.SlideNumber] = slide.HiddenUntil
		combined[slide.SlideNumber] = slide.HiddenUntil
	}
	serialized, err := json.Marshal(combined)
	if err != nil {
		return false, err
	}
	patches, err := s.visibilityPatches(ctx, owner, changes)
	if err != nil {
		return false, err
	}

	if len(patches) == 0 {
		// An interrupted update can have left the unit hidden. Its release date
		// is then restored here.
		for i, unit := range units {
			if courseindex.SameDate(unit.Properties["release_date"], request.ReleaseDate) && sameVisibility(storedVisibility[i], combined) {
				continue
			}
			properties := map[string]any{"release_date": request.ReleaseDate, "slide_visibility": string(serialized)}
			if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, properties); err != nil {
				return false, err
			}
		}
		return true, nil
	}

	// The unit is hidden while its rows change, so students never see a slide
	// too early. If a write fails, it stays hidden until Artemis sends the
	// update again.
	neverReleased := time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)
	for _, unit := range units {
		properties := map[string]any{"release_date": neverReleased, "slide_visibility": string(serialized)}
		if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, properties); err != nil {
			return false, err
		}
	}
	for _, patch := range patches {
		if err := s.db.Patch(ctx, patch.collection, patch.rowID, map[string]any{"hidden_until": patch.hiddenUntil}); err != nil {
			return false, err
		}
	}
	for _, unit := range units {
		if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, map[string]any{"release_date": request.ReleaseDate}); err != nil {
			return false, err
		}
	}
	return true, nil
}

// visibilityPatch is a new date for one row.
type visibilityPatch struct {
	collection  string
	rowID       string
	hiddenUntil *time.Time
}

// visibilityPatches returns the rows whose dates differ from changes.
func (s *Service) visibilityPatches(ctx context.Context, owner courseindex.Owner, changes slideVisibility) ([]visibilityPatch, error) {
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
		rows, capped, err := s.index().Owned(ctx, collection, owner, vector.ContainsAny("page_number", pages), s.index().RowLimit(), properties...)
		if err != nil {
			return nil, err
		}
		if capped {
			// Too many rows for one query. Read them page by page.
			rows = nil
			for _, page := range pages {
				pageRows, err := s.index().AllOwned(ctx, collection, owner, vector.Equal("page_number", page), properties)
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
