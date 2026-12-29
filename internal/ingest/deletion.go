package ingest

// This file deletes lecture units.

import (
	"context"
	"errors"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/vector"
)

// DeleteLectures deletes all rows of the given units. It continues after a
// failure, so that as much as possible is removed, and returns all failures at
// the end. Deleting a unit that does not exist is no error.
func (s *Service) DeleteLectures(ctx context.Context, request api.LecturesDeletionExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
	reporter.Progress(nil)
	ctx = vector.WithRetryBudget(ctx)
	if err := s.db.EnsureSchema(ctx); err != nil {
		return nil, job.Failure(ctx, job.PurgeFailed, "Could not prepare the lecture index.", err)
	}
	var failures []error
	for _, unit := range request.PyrisLectureUnits {
		owner := courseindex.UnitOwner(request.Settings.ArtemisBaseUrl, unit)
		release, err := s.locks.acquire(ctx, owner)
		if err != nil {
			return nil, err
		}
		for _, collection := range []string{vector.Lectures, vector.LectureTranscriptions, vector.LectureUnitSegments, vector.LectureUnits} {
			if err := s.index().Purge(ctx, collection, owner, nil); err != nil {
				failures = append(failures, err)
			}
		}
		release()
	}
	if len(failures) > 0 {
		return nil, job.Failure(ctx, job.PurgeFailed, "Could not remove all lecture content.", errors.Join(failures...))
	}
	return nil, nil
}
