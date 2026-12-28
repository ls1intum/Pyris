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

func (s *Service) audit(ctx context.Context, input api.LectureUnitPageDTO, plan lecturePlan, writtenUnit string) error {
	pages, err := s.auditPages(ctx, plan)
	if err != nil {
		return err
	}
	if !plan.pdf.Present {
		if len(pages) > 0 {
			return errors.New("page chunks remain for a unit without a PDF")
		}
	} else {
		manifest, known := plan.pdf.ChunkCounts, plan.pdf.ChunkCounts != nil
		if !known {
			manifest, known = slides.ParseChunkCounts(plan.previous.Properties["expected_chunk_counts"])
		}
		valid, display := slides.Complete(pages, len(plan.pdf.DisplayNumbers), api.Value(input.AttachmentVersion), plan.pdf.Language, manifest, known)
		if !valid || !slices.Equal(display, plan.pdf.DisplayNumbers) {
			return errors.New("stored PDF pages do not match the prepared generation")
		}
	}
	transcripts, err := s.index().AllOwned(ctx, vector.LectureTranscriptions, plan.id, vector.Filter{}, transcript.Properties)
	if err != nil {
		return err
	}
	if plan.transcript.Replaced {
		// Indexed values were checked before the sweep. Check it kept every
		// prepared row and left no stale siblings.
		if !haveWrittenRows(transcripts, plan.transcript.Prepared) {
			return errors.New("stored transcript does not match the prepared generation")
		}
	} else if !transcript.Complete(transcripts, plan.transcript.Groups, input.ContentFingerprint) {
		return errors.New("the stored transcript is no longer complete")
	}
	segments, err := s.index().AllOwned(ctx, vector.LectureUnitSegments, plan.id, vector.Filter{}, summary.Properties)
	if err != nil {
		return err
	}
	if !summary.Complete(segments, plan.summary, input.ContentFingerprint, plan.pdf.DisplayNumbers) ||
		(plan.summary.Segments.Replaced && !haveWrittenRows(segments, plan.summary.Segments.Prepared)) {
		return errors.New("stored slide summaries do not match the prepared generation")
	}
	units, err := s.index().AllOwned(ctx, vector.LectureUnits, plan.id, vector.Filter{}, []string{"content_fingerprint", "ingestion_run_id"})
	if err != nil {
		return err
	}
	if len(units) != 1 || units[0].ID != writtenUnit || units[0].Properties["ingestion_run_id"] != plan.runID ||
		!courseindex.EqualOptional(courseindex.Optional[string](units[0].Properties, "content_fingerprint"), input.ContentFingerprint) {
		return fmt.Errorf("expected exactly one current lecture unit record, found %d records", len(units))
	}
	return nil
}

func (s *Service) auditPages(ctx context.Context, plan lecturePlan) ([]vector.Hit, error) {
	pages, err := s.index().AllOwned(ctx, vector.Lectures, plan.id, vector.Filter{}, slides.Properties)
	if err != nil || !plan.pdf.Replaced || haveWrittenRows(pages, plan.pdf.Prepared) {
		return pages, err
	}
	for range s.cfg.LectureIngestion.ConvergenceMaxEscalations {
		// If stale index rows temporarily evaded the first sweep, remove them
		// by verified identity while preserving the pages already written.
		if len(pages) < len(plan.pdf.Prepared) {
			break
		}
		if err := s.index().Purge(ctx, vector.Lectures, plan.id, courseindex.ObjectIDs(plan.pdf.Prepared)); err != nil {
			return nil, err
		}
		pages, err = s.index().AllOwned(ctx, vector.Lectures, plan.id, vector.Filter{}, slides.Properties)
		if err != nil || haveWrittenRows(pages, plan.pdf.Prepared) {
			return pages, err
		}
	}
	return nil, errors.New("stored PDF chunks did not converge to the prepared generation")
}

func haveWrittenRows(rows []vector.Hit, objects []vector.Object) bool {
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
