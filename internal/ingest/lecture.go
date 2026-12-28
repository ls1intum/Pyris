package ingest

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

type lecturePlan struct {
	id         courseindex.Owner
	runID      string
	previous   vector.Hit
	pdf        slides.Plan
	transcript transcript.Plan
	summary    summary.Plan
}

func (s *Service) Lecture(ctx context.Context, dto api.IngestionPipelineExecutionDto, cb callback.Reporter) (fields callback.Fields, err error) {
	ctx = vector.WithRetry(ctx)
	p := &job.Progress{Callback: cb}
	fields = make(callback.Fields)
	defer func() { fields["tokens"] = p.Usage() }()
	if err := s.db.Ensure(ctx); err != nil {
		return fields, job.Failure(ctx, job.WriteFailed, "Could not prepare the lecture index.", err)
	}
	key := courseindex.UnitOwner(dto.Settings.ArtemisBaseUrl, dto.PyrisLectureUnit)
	plan := lecturePlan{id: key, runID: uuid.NewString()}
	plan.previous, err = s.readInitialUnit(ctx, key)
	if err != nil {
		return fields, job.Failure(ctx, job.AuditFailed, "Could not read the indexed lecture unit.", err)
	}
	if err := (&video.Transcriber{Config: s.cfg, Models: s.models}).Process(ctx, p, &dto); err != nil {
		return fields, err
	}
	plan.pdf, err = (&slides.Preparer{Config: s.cfg, Models: s.models, Index: s.index()}).Prepare(ctx, p, key, dto, plan.runID, plan.previous.Properties)
	if err != nil {
		return fields, err
	}
	if err := s.storeSource(ctx, key, vector.Lectures, plan.pdf.Replacement, &plan.pdf); err != nil {
		return fields, err
	}
	plan.transcript, err = (&transcript.Preparer{Config: s.cfg, Models: s.models, Index: s.index()}).Prepare(ctx, p, key, dto, plan.runID)
	if err != nil {
		return fields, err
	}
	if err := s.storeSource(ctx, key, vector.LectureTranscriptions, plan.transcript.Replacement, nil); err != nil {
		return fields, err
	}
	plan.summary, err = (&summary.Preparer{Config: s.cfg, Models: s.models, Index: s.index()}).Prepare(ctx, p, key, dto, plan.pdf, plan.transcript, plan.previous)
	if err != nil {
		return fields, err
	}
	if err := s.commitLecture(ctx, p, dto.PyrisLectureUnit, plan); err != nil {
		return fields, err
	}
	if plan.pdf.Present {
		fields["displayPageNumbers"] = plan.pdf.DisplayNumbers
	} else if dto.PyrisLectureUnit.DisplayPageNumbers != nil {
		fields["displayPageNumbers"] = *dto.PyrisLectureUnit.DisplayPageNumbers
	}
	return fields, nil
}

func (s *Service) readInitialUnit(ctx context.Context, key courseindex.Owner) (vector.Hit, error) {
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return vector.Hit{}, err
	}
	defer release()
	rows, err := s.index().AllOwned(ctx, vector.LectureUnits, key, vector.Filter{}, unitProperties)
	if len(rows) == 0 {
		return vector.Hit{}, err
	}
	return rows[0], err
}

func (s *Service) LectureExists(ctx context.Context, baseURL string, courseID, lectureID, unitID int) (bool, error) {
	if err := s.db.Ensure(ctx); err != nil {
		return false, err
	}
	key := courseindex.Owner{BaseURL: baseURL, CourseID: courseID, LectureID: lectureID, UnitID: unitID}
	rows, capped, err := s.index().Owned(ctx, vector.LectureUnits, key, vector.Filter{}, s.index().RowLimit())
	if err == nil && capped && len(rows) == 0 {
		err = fmt.Errorf("lecture unit %d lookup reached the row limit", unitID)
	}
	return len(rows) > 0, err
}
