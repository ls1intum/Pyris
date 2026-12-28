package ingest

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) audit(ctx context.Context, input api.LectureUnitPageDTO, plan lecturePlan, writtenUnit string) error {
	pages, err := s.auditPages(ctx, plan)
	if err != nil {
		return err
	}
	if !plan.pdf.present {
		if len(pages) > 0 {
			return errors.New("page chunks remain for a unit without a PDF")
		}
	} else {
		manifest, known := plan.pdf.counts, plan.pdf.counts != nil
		if !known {
			manifest, known = parseChunkCounts(plan.previous.Properties["expected_chunk_counts"])
		}
		valid, display := completePages(pages, len(plan.pdf.display), api.Value(input.AttachmentVersion), plan.pdf.language, manifest, known)
		if !valid || !slices.Equal(display, plan.pdf.display) {
			return errors.New("stored PDF pages do not match the prepared generation")
		}
	}
	transcripts, err := s.mutationRows(ctx, vector.LectureTranscriptions, plan.id, vector.Filter{}, transcriptProperties)
	if err != nil {
		return err
	}
	if plan.transcript.replaced {
		// Indexed values were checked before the sweep. Check it kept every
		// prepared row and left no stale siblings.
		if !haveWrittenRows(transcripts, plan.transcript.objects) {
			return errors.New("stored transcript does not match the prepared generation")
		}
	} else if !completeTranscript(transcripts, plan.transcript.groups, input.ContentFingerprint) {
		return errors.New("the stored transcript is no longer complete")
	}
	segments, err := s.mutationRows(ctx, vector.LectureUnitSegments, plan.id, vector.Filter{}, segmentProperties)
	if err != nil {
		return err
	}
	if !completeSegments(segments, plan.summary, input.ContentFingerprint, plan.pdf.display) ||
		(plan.summary.segments.replaced && !haveWrittenRows(segments, plan.summary.segments.objects)) {
		return errors.New("stored slide summaries do not match the prepared generation")
	}
	units, err := s.mutationRows(ctx, vector.LectureUnits, plan.id, vector.Filter{}, []string{"content_fingerprint", "ingestion_run_id"})
	if err != nil {
		return err
	}
	if len(units) != 1 || units[0].ID != writtenUnit || units[0].Properties["ingestion_run_id"] != plan.runID ||
		!equalOptional(optionalProperty[string](units[0].Properties, "content_fingerprint"), input.ContentFingerprint) {
		return fmt.Errorf("expected exactly one current lecture unit record, found %d records", len(units))
	}
	return nil
}

func (s *Service) auditPages(ctx context.Context, plan lecturePlan) ([]vector.Hit, error) {
	pages, err := s.mutationRows(ctx, vector.Lectures, plan.id, vector.Filter{}, chunkProperties)
	if err != nil || !plan.pdf.replaced || haveWrittenRows(pages, plan.pdf.objects) {
		return pages, err
	}
	for range s.cfg.LectureIngestion.ConvergenceMaxEscalations {
		// If stale index rows temporarily evaded the first sweep, remove them
		// by verified identity while preserving the pages already written.
		if len(pages) < len(plan.pdf.objects) {
			break
		}
		if err := s.purge(ctx, vector.Lectures, plan.id, objectIDs(plan.pdf.objects)); err != nil {
			return nil, err
		}
		pages, err = s.mutationRows(ctx, vector.Lectures, plan.id, vector.Filter{}, chunkProperties)
		if err != nil || haveWrittenRows(pages, plan.pdf.objects) {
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
