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

func (s *Service) commitLecture(ctx context.Context, p *job.Progress, input api.LectureUnitPageDTO, plan lecturePlan) error {
	release, err := s.locks.acquire(ctx, plan.id)
	if err != nil {
		return err
	}
	defer release()

	units, err := s.index().AllOwned(ctx, vector.LectureUnits, plan.id, vector.Filter{}, unitProperties)
	if err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture unit metadata.", err)
	}
	latest := map[string]any{}
	if len(units) > 0 {
		latest = units[0].Properties
	}
	snapshot, err := s.latestVisibility(ctx, plan.id, latest)
	if err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not refresh the lecture slide visibility.", err)
	}
	if plan.pdf.Present {
		setVisibility(plan.summary.Segments.Prepared, snapshot)
	}
	properties, err := lectureProperties(input, plan, latest, snapshot)
	if err != nil {
		return job.Failure(ctx, job.WriteFailed, "Could not prepare the lecture unit record.", err)
	}
	unit := vector.Object{ID: uuid.NewString(), Properties: properties, Vector: plan.summary.Vector}
	mutations := []lectureMutation{
		{vector.LectureUnitSegments, plan.summary.Segments},
		{vector.LectureUnits, courseindex.Replacement{Replaced: true, Prepared: []vector.Object{unit}}},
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

	p.Phase("audit")
	if err := s.audit(ctx, input, plan, unit.ID); err != nil {
		return job.Failure(ctx, job.AuditFailed, "Could not verify the indexed lecture unit.", err)
	}
	return ctx.Err()
}

func (s *Service) latestVisibility(ctx context.Context, key courseindex.Owner, unit map[string]any) (slideVisibility, error) {
	snapshot, err := decodeVisibility(unit["slide_visibility"])
	if err != nil || unit["slide_visibility"] != nil {
		return snapshot, err
	}
	pages, err := s.index().AllOwned(ctx, vector.Lectures, key, vector.Filter{}, []string{"page_number", "hidden_until"})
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
	properties := plan.id.Properties()
	updatedMetadata := metadata(input.CourseName, input.CourseDescription, input.LectureName, input.LectureUnitName, input.LectureUnitLink, input.VideoLink)
	for property := range updatedMetadata {
		if latest[property] != plan.previous.Properties[property] {
			updatedMetadata[property] = latest[property]
		}
	}
	maps.Copy(properties, updatedMetadata)
	lang := plan.pdf.Language
	if plan.transcript.Language != "" {
		lang = plan.transcript.Language
	}
	if declared := strings.TrimSpace(api.Value(input.CourseLanguage)); declared != "" {
		lang = declared
	}
	properties["course_language"] = lang
	properties["lecture_unit_summary"] = plan.summary.Text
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
	return properties, plan.pdf.Describe(properties)
}
