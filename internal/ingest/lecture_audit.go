package ingest

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/summary"
	"github.com/ls1intum/Pyris/internal/ingest/transcript"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) auditLecture(ctx context.Context, unit api.LectureUnitPageDTO, plan lecturePlan, unitRowID string) error {
	pages, err := s.readAuditedPages(ctx, plan)
	if err != nil {
		return err
	}
	if !plan.slides.HasPDF {
		if len(pages) > 0 {
			return errors.New("page chunks remain for a unit without a PDF")
		}
	} else {
		expectedCounts, countsKnown := plan.slides.ChunkCounts, plan.slides.ChunkCounts != nil
		if !countsKnown {
			expectedCounts, countsKnown = slides.ParseChunkCounts(plan.previous.Properties["expected_chunk_counts"])
		}
		isComplete, displayNumbers := slides.IsComplete(pages, len(plan.slides.DisplayNumbers), api.Value(unit.AttachmentVersion), plan.slides.Language, expectedCounts, countsKnown)
		if !isComplete || !slices.Equal(displayNumbers, plan.slides.DisplayNumbers) {
			return errors.New("stored PDF pages do not match the prepared generation")
		}
	}
	transcripts, err := s.index().AllOwned(ctx, vector.LectureTranscriptions, plan.owner, vector.Filter{}, transcript.Properties)
	if err != nil {
		return err
	}
	if plan.transcript.Replaced {
		// Indexed values were checked before the sweep. Check it kept every
		// prepared row and left no stale siblings.
		if !containExactly(transcripts, plan.transcript.Prepared) {
			return errors.New("stored transcript does not match the prepared generation")
		}
	} else if !transcript.IsComplete(transcripts, plan.transcript.Groups, unit.ContentFingerprint) {
		return errors.New("the stored transcript is no longer complete")
	}
	segments, err := s.index().AllOwned(ctx, vector.LectureUnitSegments, plan.owner, vector.Filter{}, summary.Properties)
	if err != nil {
		return err
	}
	if !summary.IsComplete(segments, plan.summary, unit.ContentFingerprint, plan.slides.DisplayNumbers) ||
		(plan.summary.Segments.Replaced && !containExactly(segments, plan.summary.Segments.Prepared)) {
		return errors.New("stored slide summaries do not match the prepared generation")
	}
	unitRows, err := s.index().AllOwned(ctx, vector.LectureUnits, plan.owner, vector.Filter{}, []string{"content_fingerprint", "ingestion_run_id"})
	if err != nil {
		return err
	}
	if len(unitRows) != 1 || unitRows[0].ID != unitRowID || unitRows[0].Properties["ingestion_run_id"] != plan.runID ||
		!courseindex.EqualOptional(courseindex.Optional[string](unitRows[0].Properties, "content_fingerprint"), unit.ContentFingerprint) {
		return fmt.Errorf("expected exactly one current lecture unit record, found %d records", len(unitRows))
	}
	return nil
}

func (s *Service) readAuditedPages(ctx context.Context, plan lecturePlan) ([]vector.Hit, error) {
	pages, err := s.index().AllOwned(ctx, vector.Lectures, plan.owner, vector.Filter{}, slides.Properties)
	if err != nil || !plan.slides.Replaced || containExactly(pages, plan.slides.Prepared) {
		return pages, err
	}
	for range s.cfg.LectureIngestion.ConvergenceMaxEscalations {
		// If stale index rows temporarily evaded the first sweep, remove them
		// by verified identity while preserving the pages already written.
		if len(pages) < len(plan.slides.Prepared) {
			break
		}
		if err := s.index().Purge(ctx, vector.Lectures, plan.owner, courseindex.ObjectIDs(plan.slides.Prepared)); err != nil {
			return nil, err
		}
		pages, err = s.index().AllOwned(ctx, vector.Lectures, plan.owner, vector.Filter{}, slides.Properties)
		if err != nil || containExactly(pages, plan.slides.Prepared) {
			return pages, err
		}
	}
	return nil, errors.New("stored PDF chunks did not converge to the prepared generation")
}

func containExactly(rows []vector.Hit, objects []vector.Object) bool {
	if len(rows) != len(objects) {
		return false
	}
	written := make(map[string]bool, len(objects))
	for _, object := range objects {
		written[object.ID] = true
	}
	for _, row := range rows {
		if !written[row.ID] {
			return false
		}
	}
	return true
}
