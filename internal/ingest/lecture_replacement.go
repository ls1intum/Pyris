package ingest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/summary"
	"github.com/ls1intum/Pyris/internal/vector"
)

type collectionReplacement struct {
	collection string
	rows       courseindex.Replacement
}

// storeSource replaces or removes the pages or the transcript before the next
// step starts. They cost most of the model calls of a run, and the next
// attempt reuses them if a later step fails.
func (s *Service) storeSource(ctx context.Context, owner courseindex.Owner, collection string, rows courseindex.Replacement, slidePlan *slides.Plan) error {
	if !rows.Replaced {
		return ctx.Err()
	}
	release, err := s.locks.acquire(ctx, owner)
	if err != nil {
		return err
	}
	defer release()
	storedUnits, err := s.index().AllOwned(ctx, vector.LectureUnits, owner, vector.Filter{}, unitProperties)
	if err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture unit metadata.", err)
	}
	if err := s.markSummariesOutdated(ctx, owner, storedUnits, len(rows.Prepared) == 0); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not replace the lecture content.", err)
	}
	if slidePlan != nil {
		var storedProperties map[string]any
		if len(storedUnits) > 0 {
			storedProperties = storedUnits[0].Properties
		}
		visibility, err := s.storedVisibility(ctx, owner, storedProperties)
		if err != nil {
			return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture slide visibility.", err)
		}
		setVisibility(rows.Prepared, visibility)
	}
	if err := s.replaceRows(ctx, owner, collectionReplacement{collection, rows}); err != nil {
		return err
	}
	if slidePlan != nil && len(storedUnits) > 0 {
		// The old page counts would make the next attempt reject these pages.
		quality := make(map[string]any)
		if err = slidePlan.SetUnitProperties(quality); err == nil {
			err = s.db.Patch(ctx, vector.LectureUnits, storedUnits[0].ID, quality)
		}
	}
	if err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not store the prepared lecture content.", err)
	}
	return ctx.Err()
}

// replaceRows keeps one row marked as unfinished until all rows are verified.
// Neither this service nor the Python service then takes an interrupted write
// for the complete pages or the complete transcript.
func (s *Service) replaceRows(ctx context.Context, owner courseindex.Owner, replacement collectionReplacement) error {
	objects := replacement.rows.Prepared
	if len(objects) == 0 {
		return s.removeReplaced(ctx, owner, replacement)
	}
	markerField, unfinishedValue := "display_page_number", any(nil)
	if replacement.collection == vector.LectureTranscriptions {
		markerField, unfinishedValue = "content_fingerprint", "unfinished"
	}
	finalValue := objects[0].Properties[markerField]
	objects[0].Properties[markerField] = unfinishedValue
	for _, part := range [][]vector.Object{objects[:1], objects[1:]} {
		if err := s.writeVerified(ctx, owner, collectionReplacement{replacement.collection, courseindex.Replacement{Prepared: part}}); err != nil {
			return err
		}
	}
	if err := s.removeReplaced(ctx, owner, replacement); err != nil {
		return err
	}
	objects[0].Properties[markerField] = finalValue
	if err := s.db.Patch(ctx, replacement.collection, objects[0].ID, map[string]any{markerField: finalValue}); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not store the prepared lecture content.", err)
	}
	return nil
}

// outdateSummaries marks the stored summaries before their source changes. A
// retry and Artemis then see that the unit is not finished, even if the source
// is complete and the fingerprint of the request is the same.
func (s *Service) markSummariesOutdated(ctx context.Context, owner courseindex.Owner, units []vector.Hit, sourceRemoved bool) error {
	for _, unit := range units {
		if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, map[string]any{"content_fingerprint": nil}); err != nil {
			return err
		}
	}
	if !sourceRemoved {
		return nil
	}
	// Nothing would connect summaries from before fingerprints existed with
	// the source that is removed now.
	segments, err := s.index().AllOwned(ctx, vector.LectureUnitSegments, owner, vector.Filter{}, summary.Properties)
	if err != nil {
		return err
	}
	var withFingerprint []string
	for _, segment := range segments {
		if segment.Properties["content_fingerprint"] != nil {
			withFingerprint = append(withFingerprint, segment.ID)
		}
	}
	return s.index().Purge(ctx, vector.LectureUnitSegments, owner, withFingerprint)
}

// write makes every prepared row readable in the object store and searchable
// in the index before the caller removes an earlier one.
func (s *Service) writeVerified(ctx context.Context, owner courseindex.Owner, replacement collectionReplacement) error {
	if len(replacement.rows.Prepared) == 0 {
		return nil
	}
	if err := s.index().WriteConfirmed(ctx, replacement.collection, replacement.rows.Prepared); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not store the prepared lecture content.", err)
	}
	if err := s.index().CheckIndexed(ctx, replacement.collection, owner, replacement.rows.Prepared); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not verify the stored lecture content.", err)
	}
	return nil
}

func (s *Service) removeReplaced(ctx context.Context, owner courseindex.Owner, replacement collectionReplacement) error {
	if !replacement.rows.Replaced {
		return nil
	}
	if err := s.index().Purge(ctx, replacement.collection, owner, courseindex.ObjectIDs(replacement.rows.Prepared)); err != nil {
		return job.Failure(ctx, job.PurgeFailed, "Could not remove earlier lecture content.", err)
	}
	return nil
}
