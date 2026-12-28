package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/vector"
)

var unitProperties = append(slices.Clone(metadataFields),
	"course_language", "release_date", "slide_visibility", "content_fingerprint",
	"ingestion_run_id", "expected_chunk_counts", "ingestion_pipeline_version", "quality_score", "quality_flags",
)

func (s *Service) commitLecture(ctx context.Context, progress *job.Progress, unit api.LectureUnitPageDTO, plan lecturePlan) error {
	release, err := s.locks.acquire(ctx, plan.owner)
	if err != nil {
		return err
	}
	defer release()

	storedUnits, err := s.index().AllOwned(ctx, vector.LectureUnits, plan.owner, vector.Filter{}, unitProperties)
	if err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture unit metadata.", err)
	}
	storedProperties := map[string]any{}
	if len(storedUnits) > 0 {
		storedProperties = storedUnits[0].Properties
	}
	visibility, err := s.storedVisibility(ctx, plan.owner, storedProperties)
	if err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture slide visibility.", err)
	}
	if plan.slides.HasPDF {
		setVisibility(plan.summary.Segments.Prepared, visibility)
	}
	properties, err := unitRecordProperties(unit, plan, storedProperties, visibility)
	if err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not prepare the lecture unit record.", err)
	}
	unitRow := vector.Object{ID: uuid.NewString(), Properties: properties, Vector: plan.summary.Vector}
	replacements := []collectionReplacement{
		{vector.LectureUnitSegments, plan.summary.Segments},
		{vector.LectureUnits, courseindex.Replacement{Replaced: true, Prepared: []vector.Object{unitRow}}},
	}
	for _, replacement := range replacements {
		if err := s.writeVerified(ctx, plan.owner, replacement); err != nil {
			return err
		}
	}
	for _, replacement := range replacements {
		if err := s.removeReplaced(ctx, plan.owner, replacement); err != nil {
			return err
		}
	}

	progress.ReportStage("audit")
	if err := s.auditLecture(ctx, unit, plan, unitRow.ID); err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not verify the indexed lecture unit.", err)
	}
	return ctx.Err()
}

func (s *Service) storedVisibility(ctx context.Context, owner courseindex.Owner, unitRow map[string]any) (slideVisibility, error) {
	visibility, err := decodeVisibility(unitRow["slide_visibility"])
	if err != nil || unitRow["slide_visibility"] != nil {
		return visibility, err
	}
	pages, err := s.index().AllOwned(ctx, vector.Lectures, owner, vector.Filter{}, []string{"page_number", "hidden_until"})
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
		if previous := visibility[number]; previous == nil || parsed.After(*previous) {
			visibility[number] = &parsed
		}
	}
	return visibility, nil
}

func setVisibility(objects []vector.Object, visibility slideVisibility) {
	for _, object := range objects {
		page, _ := object.Properties["page_number"].(int)
		object.Properties["hidden_until"] = visibility[page]
	}
}

func unitRecordProperties(unit api.LectureUnitPageDTO, plan lecturePlan, storedProperties map[string]any, visibility slideVisibility) (map[string]any, error) {
	properties := plan.owner.Properties()
	updatedMetadata := metadataProperties(unit.CourseName, unit.CourseDescription, unit.LectureName, unit.LectureUnitName, unit.LectureUnitLink, unit.VideoLink)
	for property := range updatedMetadata {
		if storedProperties[property] != plan.previous.Properties[property] {
			updatedMetadata[property] = storedProperties[property]
		}
	}
	maps.Copy(properties, updatedMetadata)
	courseLanguage := plan.slides.Language
	if plan.transcript.Language != "" {
		courseLanguage = plan.transcript.Language
	}
	if declared := strings.TrimSpace(api.Value(unit.CourseLanguage)); declared != "" {
		courseLanguage = declared
	}
	properties["course_language"] = courseLanguage
	properties["lecture_unit_summary"] = plan.summary.Text
	properties["content_fingerprint"] = unit.ContentFingerprint
	properties["ingestion_run_id"] = plan.runID
	properties["release_date"] = storedProperties["release_date"]
	properties["expected_chunk_counts"] = storedProperties["expected_chunk_counts"]
	properties["ingestion_pipeline_version"] = storedProperties["ingestion_pipeline_version"]
	properties["quality_score"] = storedProperties["quality_score"]
	properties["quality_flags"] = storedProperties["quality_flags"]

	serialized, err := json.Marshal(visibility)
	if err != nil {
		return nil, err
	}
	properties["slide_visibility"] = string(serialized)
	return properties, plan.slides.SetUnitProperties(properties)
}
