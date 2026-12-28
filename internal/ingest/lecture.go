package ingest

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/vector"
)

type lecturePlan struct {
	id         identity
	runID      string
	previous   vector.Hit
	pdf        pdfPlan
	transcript transcriptPlan
	summary    unitSummary
}

func (s *Service) Lecture(ctx context.Context, dto api.IngestionPipelineExecutionDto, cb callback.Reporter) (fields callback.Fields, err error) {
	ctx = vector.WithRetry(ctx)
	p := &runProgress{callback: cb}
	fields = make(callback.Fields)
	defer func() { fields["tokens"] = p.tokens() }()
	if err := s.db.Ensure(ctx); err != nil {
		return fields, stableFailure(ctx, writeFailed, "Could not prepare the lecture index.", err)
	}
	key := lectureIdentity(dto.Settings.ArtemisBaseUrl, dto.PyrisLectureUnit)
	plan := lecturePlan{id: key, runID: uuid.NewString()}
	plan.previous, err = s.readInitialUnit(ctx, key)
	if err != nil {
		return fields, stableFailure(ctx, auditFailed, "Could not read the indexed lecture unit.", err)
	}
	if err := s.processVideo(ctx, p, &dto); err != nil {
		return fields, err
	}
	plan.pdf, err = s.preparePDF(ctx, p, key, dto, plan.runID, plan.previous.Properties)
	if err != nil {
		return fields, err
	}
	if err := s.storeSource(ctx, key, vector.Lectures, plan.pdf.sourcePlan, &plan.pdf); err != nil {
		return fields, err
	}
	plan.transcript, err = s.prepareTranscript(ctx, p, key, dto, plan.runID)
	if err != nil {
		return fields, err
	}
	if err := s.storeSource(ctx, key, vector.LectureTranscriptions, plan.transcript.sourcePlan, nil); err != nil {
		return fields, err
	}
	plan.summary, err = s.prepareSummaries(ctx, p, key, dto, plan.pdf, plan.transcript, plan.previous)
	if err != nil {
		return fields, err
	}
	if err := s.commitLecture(ctx, p, dto.PyrisLectureUnit, plan); err != nil {
		return fields, err
	}
	if plan.pdf.present {
		fields["displayPageNumbers"] = plan.pdf.display
	} else if dto.PyrisLectureUnit.DisplayPageNumbers != nil {
		fields["displayPageNumbers"] = *dto.PyrisLectureUnit.DisplayPageNumbers
	}
	return fields, nil
}

func (s *Service) readInitialUnit(ctx context.Context, key identity) (vector.Hit, error) {
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return vector.Hit{}, err
	}
	defer release()
	rows, err := s.mutationRows(ctx, vector.LectureUnits, key, vector.Filter{}, unitProperties)
	if len(rows) == 0 {
		return vector.Hit{}, err
	}
	return rows[0], err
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
