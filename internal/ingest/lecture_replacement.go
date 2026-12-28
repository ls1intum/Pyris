package ingest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/summary"
	"github.com/ls1intum/Pyris/internal/vector"
)

// storeSource replaces or removes the pages or the transcript before the next
// step starts. They cost most of the model calls of a run, and the next
// attempt reuses them if a later step fails.
func (s *Service) storeSource(ctx context.Context, key courseindex.Owner, collection string, source courseindex.Replacement, pdf *slides.Plan) error {
	if !source.Replaced {
		return ctx.Err()
	}
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return err
	}
	defer release()
	units, err := s.index().AllOwned(ctx, vector.LectureUnits, key, vector.Filter{}, unitProperties)
	if err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture unit metadata.", err)
	}
	if err := s.outdateSummaries(ctx, key, units, len(source.Prepared) == 0); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not replace the lecture content.", err)
	}
	if pdf != nil {
		var latest map[string]any
		if len(units) > 0 {
			latest = units[0].Properties
		}
		snapshot, err := s.latestVisibility(ctx, key, latest)
		if err != nil {
			return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture slide visibility.", err)
		}
		setVisibility(source.Prepared, snapshot)
	}
	if err := s.replaceRows(ctx, key, lectureMutation{collection, source}); err != nil {
		return err
	}
	if pdf != nil && len(units) > 0 {
		// The old page counts would make the next attempt reject these pages.
		quality := make(map[string]any)
		if err = pdf.Describe(quality); err == nil {
			err = s.db.Patch(ctx, vector.LectureUnits, units[0].ID, quality)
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
func (s *Service) replaceRows(ctx context.Context, key courseindex.Owner, mutation lectureMutation) error {
	objects := mutation.plan.Prepared
	if len(objects) == 0 {
		return s.removeOther(ctx, key, mutation)
	}
	field, unfinished := "display_page_number", any(nil)
	if mutation.collection == vector.LectureTranscriptions {
		field, unfinished = "content_fingerprint", "unfinished"
	}
	final := objects[0].Properties[field]
	objects[0].Properties[field] = unfinished
	for _, part := range [][]vector.Object{objects[:1], objects[1:]} {
		if err := s.write(ctx, key, lectureMutation{mutation.collection, courseindex.Replacement{Prepared: part}}); err != nil {
			return err
		}
	}
	if err := s.removeOther(ctx, key, mutation); err != nil {
		return err
	}
	objects[0].Properties[field] = final
	if err := s.db.Patch(ctx, mutation.collection, objects[0].ID, map[string]any{field: final}); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not store the prepared lecture content.", err)
	}
	return nil
}

// outdateSummaries marks the stored summaries before their source changes. A
// retry and Artemis then see that the unit is not finished, even if the source
// is complete and the fingerprint of the request is the same.
func (s *Service) outdateSummaries(ctx context.Context, key courseindex.Owner, units []vector.Hit, removed bool) error {
	for _, unit := range units {
		if err := s.db.Patch(ctx, vector.LectureUnits, unit.ID, map[string]any{"content_fingerprint": nil}); err != nil {
			return err
		}
	}
	if !removed {
		return nil
	}
	// Nothing would connect summaries from before fingerprints existed with
	// the source that is removed now.
	segments, err := s.index().AllOwned(ctx, vector.LectureUnitSegments, key, vector.Filter{}, summary.Properties)
	if err != nil {
		return err
	}
	var stamped []string
	for _, segment := range segments {
		if segment.Properties["content_fingerprint"] != nil {
			stamped = append(stamped, segment.ID)
		}
	}
	return s.index().Purge(ctx, vector.LectureUnitSegments, key, stamped)
}

// write makes every prepared row readable in the object store and searchable
// in the index before the caller removes an earlier one.
func (s *Service) write(ctx context.Context, key courseindex.Owner, mutation lectureMutation) error {
	if len(mutation.plan.Prepared) == 0 {
		return nil
	}
	if err := s.index().WriteConfirmed(ctx, mutation.collection, mutation.plan.Prepared); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not store the prepared lecture content.", err)
	}
	if err := s.index().CheckIndexed(ctx, mutation.collection, key, mutation.plan.Prepared); err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not verify the stored lecture content.", err)
	}
	return nil
}

func (s *Service) removeOther(ctx context.Context, key courseindex.Owner, mutation lectureMutation) error {
	if !mutation.plan.Replaced {
		return nil
	}
	if err := s.index().Purge(ctx, mutation.collection, key, courseindex.ObjectIDs(mutation.plan.Prepared)); err != nil {
		return job.Failure(ctx, job.PurgeFailed, "Could not remove earlier lecture content.", err)
	}
	return nil
}

type lectureMutation struct {
	collection string
	plan       courseindex.Replacement
}
