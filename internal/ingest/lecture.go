package ingest

// This file runs a job for a lecture unit.

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/summary"
	"github.com/ls1intum/Pyris/internal/ingest/transcript"
	"github.com/ls1intum/Pyris/internal/ingest/video"
	"github.com/ls1intum/Pyris/internal/vector"
)

// lecturePlan collects the results of the steps.
type lecturePlan struct {
	owner courseindex.Owner
	// runID is new for every job. All rows that it writes contain it.
	runID string
	// previous is the record of the unit when the job has started, or empty. It
	// shows which names were changed since then.
	previous   vector.Hit
	slides     slides.Plan
	transcript transcript.Plan
	summary    summary.Plan
}

// IngestLecture writes a lecture unit, see the package documentation for the
// steps. It returns the fields of the last callback: the usage of the models,
// which is also valid with an error, and the printed slide numbers.
func (s *Service) IngestLecture(ctx context.Context, request api.IngestionPipelineExecutionDto, reporter callback.Reporter) (fields callback.Fields, err error) {
	ctx = vector.WithRetryBudget(ctx)
	progress := &job.Progress{Reporter: reporter}
	fields = make(callback.Fields)
	defer func() { fields["tokens"] = progress.Usage() }()
	if err := s.db.EnsureSchema(ctx); err != nil {
		return fields, job.Failure(ctx, job.WriteFailed, "Could not prepare the lecture index.", err)
	}
	owner := courseindex.UnitOwner(request.Settings.ArtemisBaseUrl, request.PyrisLectureUnit)
	plan := lecturePlan{owner: owner, runID: uuid.NewString()}
	plan.previous, err = s.readStoredUnit(ctx, owner)
	if err != nil {
		return fields, job.Failure(ctx, job.AuditFailed, "Could not read the indexed lecture unit.", err)
	}
	if err := (&video.Transcriber{Config: s.cfg, Models: s.models}).EnsureTranscript(ctx, progress, &request); err != nil {
		return fields, err
	}
	plan.slides, err = (&slides.Preparer{Config: s.cfg, Models: s.models, Index: s.index()}).Prepare(ctx, progress, owner, request, plan.runID, plan.previous.Properties)
	if err != nil {
		return fields, err
	}
	if err := s.storeSource(ctx, owner, vector.Lectures, plan.slides.Replacement, &plan.slides); err != nil {
		return fields, err
	}
	plan.transcript, err = (&transcript.Preparer{Config: s.cfg, Models: s.models, Index: s.index()}).Prepare(ctx, progress, owner, request, plan.runID)
	if err != nil {
		return fields, err
	}
	if err := s.storeSource(ctx, owner, vector.LectureTranscriptions, plan.transcript.Replacement, nil); err != nil {
		return fields, err
	}
	plan.summary, err = (&summary.Preparer{Config: s.cfg, Models: s.models, Index: s.index()}).Prepare(ctx, progress, owner, request, plan.slides, plan.transcript, plan.previous)
	if err != nil {
		return fields, err
	}
	if err := s.commitLecture(ctx, progress, request.PyrisLectureUnit, plan); err != nil {
		return fields, err
	}
	if plan.slides.HasPDF {
		fields["displayPageNumbers"] = plan.slides.DisplayNumbers
	} else if request.PyrisLectureUnit.DisplayPageNumbers != nil {
		fields["displayPageNumbers"] = *request.PyrisLectureUnit.DisplayPageNumbers
	}
	return fields, nil
}

// readStoredUnit returns the record of a unit, or an empty row if there is
// none. It waits for an operation that is changing it.
func (s *Service) readStoredUnit(ctx context.Context, owner courseindex.Owner) (vector.Hit, error) {
	release, err := s.locks.acquire(ctx, owner)
	if err != nil {
		return vector.Hit{}, err
	}
	defer release()
	rows, err := s.index().AllOwned(ctx, vector.LectureUnits, owner, vector.Filter{}, unitProperties)
	if len(rows) == 0 {
		return vector.Hit{}, err
	}
	return rows[0], err
}

// LectureExists reports whether a unit has a record.
func (s *Service) LectureExists(ctx context.Context, baseURL string, courseID, lectureID, unitID int) (bool, error) {
	if err := s.db.EnsureSchema(ctx); err != nil {
		return false, err
	}
	owner := courseindex.Owner{BaseURL: baseURL, CourseID: courseID, LectureID: lectureID, UnitID: unitID}
	rows, capped, err := s.index().Owned(ctx, vector.LectureUnits, owner, vector.Filter{}, s.index().RowLimit())
	if err == nil && capped && len(rows) == 0 {
		err = fmt.Errorf("lecture unit %d lookup reached the row limit", unitID)
	}
	return len(rows) > 0, err
}
