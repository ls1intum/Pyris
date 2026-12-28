package ingest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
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
	key := courseindex.Owner{BaseURL: dto.BaseUrl, CourseID: dto.CourseId, LectureID: dto.LectureId, UnitID: dto.LectureUnitId}
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return false, err
	}
	defer release()

	units, err := s.index().AllOwned(ctx, vector.LectureUnits, key, vector.Filter{}, metadataFields)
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
