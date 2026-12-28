package ingest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/vector"
)

func metadataProperties(courseName, courseDescription, lectureName, unitName, unitLink, videoLink *string) map[string]any {
	return map[string]any{
		"course_name": api.Value(courseName), "course_description": api.Value(courseDescription),
		"lecture_name": api.Value(lectureName), "lecture_unit_name": api.Value(unitName),
		"lecture_unit_link": api.Value(unitLink), "video_link": api.Value(videoLink),
	}
}

var metadataFields = []string{
	"course_name", "course_description", "lecture_name", "lecture_unit_name", "lecture_unit_link", "video_link",
}

func (s *Service) UpdateMetadata(ctx context.Context, request api.LectureUnitMetadataUpdateDTO) (bool, error) {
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

	units, err := s.index().AllOwned(ctx, vector.LectureUnits, owner, vector.Filter{}, metadataFields)
	if err != nil {
		return false, err
	}
	wantedProperties := metadataProperties(request.CourseName, request.CourseDescription, request.LectureName, request.LectureUnitName, request.LectureUnitLink, request.VideoLink)
	for _, unit := range units {
		changes := make(map[string]any)
		for field, wanted := range wantedProperties {
			if unit.Properties[field] != wanted {
				changes[field] = wanted
			}
		}
		if len(changes) > 0 {
			if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, changes); err != nil {
				return false, err
			}
		}
	}
	return len(units) > 0, nil
}
