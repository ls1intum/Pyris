package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/vector"
)

var unitProperties = append(slices.Clone(metadataFields),
	"course_language", "release_date", "slide_visibility", "content_fingerprint",
	"ingestion_run_id", "expected_chunk_counts", "ingestion_pipeline_version", "quality_score", "quality_flags",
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

// storeSource replaces or removes the pages or the transcript before the next
// step starts. They cost most of the model calls of a run, and the next
// attempt reuses them if a later step fails.
func (s *Service) storeSource(ctx context.Context, key identity, collection string, source sourcePlan, pdf *pdfPlan) error {
	if !source.replaced {
		return ctx.Err()
	}
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return err
	}
	defer release()
	units, err := s.mutationRows(ctx, vector.LectureUnits, key, vector.Filter{}, unitProperties)
	if err != nil {
		return stableFailure(ctx, auditFailed, "Could not refresh the lecture unit metadata.", err)
	}
	if err := s.outdateSummaries(ctx, key, units, len(source.objects) == 0); err != nil {
		return stableFailure(ctx, writeFailed, "Could not replace the lecture content.", err)
	}
	if pdf != nil {
		var latest map[string]any
		if len(units) > 0 {
			latest = units[0].Properties
		}
		snapshot, err := s.latestVisibility(ctx, key, latest)
		if err != nil {
			return stableFailure(ctx, auditFailed, "Could not refresh the lecture slide visibility.", err)
		}
		setVisibility(source.objects, snapshot)
	}
	if err := s.replaceRows(ctx, key, lectureMutation{collection, source}); err != nil {
		return err
	}
	if pdf != nil && len(units) > 0 {
		// The old page counts would make the next attempt reject these pages.
		quality := make(map[string]any)
		if err = pdf.describe(quality); err == nil {
			err = s.db.Patch(ctx, vector.LectureUnits, units[0].ID, quality)
		}
	}
	if err != nil {
		return stableFailure(ctx, writeFailed, "Could not store the prepared lecture content.", err)
	}
	return ctx.Err()
}

// replaceRows keeps one row marked as unfinished until all rows are verified.
// Neither this service nor the Python service then takes an interrupted write
// for the complete pages or the complete transcript.
func (s *Service) replaceRows(ctx context.Context, key identity, mutation lectureMutation) error {
	objects := mutation.plan.objects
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
		if err := s.write(ctx, key, lectureMutation{mutation.collection, sourcePlan{objects: part}}); err != nil {
			return err
		}
	}
	if err := s.removeOther(ctx, key, mutation); err != nil {
		return err
	}
	objects[0].Properties[field] = final
	if err := s.db.Patch(ctx, mutation.collection, objects[0].ID, map[string]any{field: final}); err != nil {
		return stableFailure(ctx, writeFailed, "Could not store the prepared lecture content.", err)
	}
	return nil
}

// outdateSummaries marks the stored summaries before their source changes. A
// retry and Artemis then see that the unit is not finished, even if the source
// is complete and the fingerprint of the request is the same.
func (s *Service) outdateSummaries(ctx context.Context, key identity, units []vector.Hit, removed bool) error {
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
	segments, err := s.mutationRows(ctx, vector.LectureUnitSegments, key, vector.Filter{}, segmentProperties)
	if err != nil {
		return err
	}
	var stamped []string
	for _, segment := range segments {
		if segment.Properties["content_fingerprint"] != nil {
			stamped = append(stamped, segment.ID)
		}
	}
	return s.purge(ctx, vector.LectureUnitSegments, key, stamped)
}

// write makes every prepared row readable in the object store and searchable
// in the index before the caller removes an earlier one.
func (s *Service) write(ctx context.Context, key identity, mutation lectureMutation) error {
	if len(mutation.plan.objects) == 0 {
		return nil
	}
	if err := s.writeAndConfirm(ctx, mutation.collection, mutation.plan.objects); err != nil {
		return stableFailure(ctx, writeFailed, "Could not store the prepared lecture content.", err)
	}
	if err := s.checkIndexedWrites(ctx, mutation.collection, key, mutation.plan.objects); err != nil {
		return stableFailure(ctx, writeFailed, "Could not verify the stored lecture content.", err)
	}
	return nil
}

func (s *Service) removeOther(ctx context.Context, key identity, mutation lectureMutation) error {
	if !mutation.plan.replaced {
		return nil
	}
	if err := s.purge(ctx, mutation.collection, key, objectIDs(mutation.plan.objects)); err != nil {
		return stableFailure(ctx, purgeFailed, "Could not remove earlier lecture content.", err)
	}
	return nil
}

type lectureMutation struct {
	collection string
	plan       sourcePlan
}

func (s *Service) commitLecture(ctx context.Context, p *runProgress, input api.LectureUnitPageDTO, plan lecturePlan) error {
	release, err := s.locks.acquire(ctx, plan.id)
	if err != nil {
		return err
	}
	defer release()

	units, err := s.mutationRows(ctx, vector.LectureUnits, plan.id, vector.Filter{}, unitProperties)
	if err != nil {
		return stableFailure(ctx, auditFailed, "Could not refresh the lecture unit metadata.", err)
	}
	latest := map[string]any{}
	if len(units) > 0 {
		latest = units[0].Properties
	}
	snapshot, err := s.latestVisibility(ctx, plan.id, latest)
	if err != nil {
		return stableFailure(ctx, auditFailed, "Could not refresh the lecture slide visibility.", err)
	}
	if plan.pdf.present {
		setVisibility(plan.summary.segments.objects, snapshot)
	}
	properties, err := lectureProperties(input, plan, latest, snapshot)
	if err != nil {
		return stableFailure(ctx, writeFailed, "Could not prepare the lecture unit record.", err)
	}
	unit := vector.Object{ID: uuid.NewString(), Properties: properties, Vector: plan.summary.vector}
	mutations := []lectureMutation{
		{vector.LectureUnitSegments, plan.summary.segments},
		{vector.LectureUnits, sourcePlan{replaced: true, objects: []vector.Object{unit}}},
	}
	for _, mutation := range mutations {
		if err := s.write(ctx, plan.id, mutation); err != nil {
			return err
		}
	}
	for _, mutation := range mutations {
		if err := s.removeOther(ctx, plan.id, mutation); err != nil {
			return err
		}
	}

	p.phase("audit")
	if err := s.audit(ctx, input, plan, unit.ID); err != nil {
		return stableFailure(ctx, auditFailed, "Could not verify the indexed lecture unit.", err)
	}
	return ctx.Err()
}

func objectIDs(objects []vector.Object) []string {
	ids := make([]string, len(objects))
	for i, object := range objects {
		ids[i] = object.ID
	}
	return ids
}

func (s *Service) checkIndexedWrites(ctx context.Context, collection string, key identity, objects []vector.Object) error {
	const batch = 250
	for start := 0; start < len(objects); start += batch {
		written := objects[start:min(len(objects), start+batch)]
		fields := make(map[string]bool)
		byID := make(map[string]vector.Object, len(written))
		for _, object := range written {
			byID[object.ID] = object
			for field := range object.Properties {
				fields[field] = true
			}
		}
		hits, err := s.db.Search(ctx, collection, vector.Query{
			Filter:     vector.And(s.scope(collection, key), vector.IDIn(objectIDs(written))),
			Limit:      len(written),
			Properties: slices.Sorted(maps.Keys(fields)),
		})
		if err != nil {
			return err
		}
		if len(hits) != len(written) {
			return fmt.Errorf("%s exposes %d of %d prepared rows", collection, len(hits), len(written))
		}
		for _, hit := range hits {
			expected, found := byID[hit.ID]
			if !found {
				return fmt.Errorf("%s returned an unexpected indexed row %s", collection, hit.ID)
			}
			for field, wanted := range expected.Properties {
				if !sameIndexedProperty(hit.Properties[field], wanted) {
					return fmt.Errorf("%s did not index %s on row %s as written", collection, field, hit.ID)
				}
			}
		}
	}
	return nil
}

func sameIndexedProperty(actual, wanted any) bool {
	switch value := wanted.(type) {
	case *string:
		if value == nil {
			return actual == nil
		}
		return actual == *value
	case *time.Time:
		return sameDate(actual, value)
	default:
		return actual == wanted
	}
}

func (s *Service) latestVisibility(ctx context.Context, key identity, unit map[string]any) (slideVisibility, error) {
	snapshot, err := decodeVisibility(unit["slide_visibility"])
	if err != nil || unit["slide_visibility"] != nil {
		return snapshot, err
	}
	pages, err := s.mutationRows(ctx, vector.Lectures, key, vector.Filter{}, []string{"page_number", "hidden_until"})
	if err != nil {
		return nil, err
	}
	for _, page := range pages {
		number, ok := page.Properties["page_number"].(int)
		if !ok || page.Properties["hidden_until"] == nil {
			continue
		}
		date, _ := page.Properties["hidden_until"].(string)
		parsed, err := time.Parse(time.RFC3339Nano, date)
		if err != nil {
			return nil, fmt.Errorf("invalid visibility date for page %d: %w", number, err)
		}
		if previous := snapshot[number]; previous == nil || parsed.After(*previous) {
			snapshot[number] = &parsed
		}
	}
	return snapshot, nil
}

func setVisibility(objects []vector.Object, snapshot slideVisibility) {
	for _, object := range objects {
		page, _ := object.Properties["page_number"].(int)
		object.Properties["hidden_until"] = snapshot[page]
	}
}

func lectureProperties(input api.LectureUnitPageDTO, plan lecturePlan, latest map[string]any, snapshot slideVisibility) (map[string]any, error) {
	properties := plan.id.ownedProperties()
	updatedMetadata := metadata(input.CourseName, input.CourseDescription, input.LectureName, input.LectureUnitName, input.LectureUnitLink, input.VideoLink)
	for property := range updatedMetadata {
		if latest[property] != plan.previous.Properties[property] {
			updatedMetadata[property] = latest[property]
		}
	}
	maps.Copy(properties, updatedMetadata)
	lang := plan.pdf.language
	if plan.transcript.language != "" {
		lang = plan.transcript.language
	}
	if declared := strings.TrimSpace(api.Value(input.CourseLanguage)); declared != "" {
		lang = declared
	}
	properties["course_language"] = lang
	properties["lecture_unit_summary"] = plan.summary.text
	properties["content_fingerprint"] = input.ContentFingerprint
	properties["ingestion_run_id"] = plan.runID
	properties["release_date"] = latest["release_date"]
	properties["expected_chunk_counts"] = latest["expected_chunk_counts"]
	properties["ingestion_pipeline_version"] = latest["ingestion_pipeline_version"]
	properties["quality_score"] = latest["quality_score"]
	properties["quality_flags"] = latest["quality_flags"]

	serialized, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	properties["slide_visibility"] = string(serialized)
	return properties, plan.pdf.describe(properties)
}

// describe adds what this run found out about the pages to the unit record.
func (p *pdfPlan) describe(properties map[string]any) error {
	if p.version {
		properties["ingestion_pipeline_version"] = PipelineVersion
	}
	if p.counts != nil {
		counts, err := json.Marshal(p.counts)
		if err != nil {
			return err
		}
		properties["expected_chunk_counts"] = string(counts)
	}
	if !p.present {
		properties["quality_score"], properties["quality_flags"] = nil, nil
	} else if p.score != nil {
		flags, err := json.Marshal(p.flags)
		if err != nil {
			return err
		}
		properties["quality_score"], properties["quality_flags"] = *p.score, string(flags)
	}
	return nil
}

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
