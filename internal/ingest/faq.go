package ingest

// This file writes, deletes and finds FAQs.

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/vector"
)

// faqRowLimit is much larger than the number of rows that one FAQ can have.
const faqRowLimit = 1000

// IngestFAQ writes an FAQ and removes its older rows. The vector contains the
// question and the answer.
func (s *Service) IngestFAQ(ctx context.Context, request api.FaqIngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
	ctx = vector.WithRetryBudget(ctx)
	reporter.Progress(nil)
	faq := request.PyrisFaqWebhookDTO
	owner := courseindex.FAQOwner(request.Settings.ArtemisBaseUrl, faq)
	// A delete or later update for this FAQ must wait for its current
	// embedding. Otherwise a slow ingest can recreate a just-deleted FAQ.
	release, err := s.locks.acquire(ctx, owner)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.db.EnsureSchema(ctx); err != nil {
		return nil, job.Failure(ctx, job.WriteFailed, "Could not prepare the FAQ index.", err)
	}

	title, answer := api.Value(faq.QuestionTitle), api.Value(faq.QuestionAnswer)
	vectors, err := s.models.Embed(ctx, job.ModelRole(request.Settings, "faq_ingestion_pipeline", "embedding"), []string{title + " : " + answer}, false)
	if err != nil {
		return nil, job.Failure(ctx, job.WriteFailed, "Could not embed the FAQ content.", err)
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, callback.Failure(job.WriteFailed, "Could not embed the FAQ content.", fmt.Errorf("invalid embedding count for a single FAQ"))
	}
	if err := s.db.EnsureFAQCollection(ctx); err != nil {
		return nil, job.Failure(ctx, job.WriteFailed, "Could not prepare the FAQ index.", err)
	}

	id := uuid.NewString()
	object := vector.Object{
		ID:     id,
		Vector: vectors[0],
		Properties: map[string]any{
			"base_url": owner.BaseURL, "course_id": owner.CourseID, "faq_id": owner.UnitID,
			"question_title": title, "question_answer": answer,
			"course_name": api.Value(faq.CourseName), "course_description": api.Value(faq.CourseDescription),
		},
	}
	if api.Value(faq.ContentFingerprint) != "" {
		object.Properties["content_fingerprint"] = *faq.ContentFingerprint
	}
	if err := s.index().WriteConfirmed(ctx, vector.FAQs, []vector.Object{object}); err != nil {
		return nil, job.Failure(ctx, job.WriteFailed, "Could not store the FAQ.", err)
	}
	if err := s.index().CheckIndexed(ctx, vector.FAQs, owner, []vector.Object{object}); err != nil {
		return nil, job.Failure(ctx, job.WriteFailed, "Could not verify the stored FAQ.", err)
	}
	if err := s.purgeFAQ(ctx, owner, id); err != nil {
		return nil, job.Failure(ctx, job.PurgeFailed, "Could not remove older FAQ rows.", err)
	}
	return nil, nil
}

// DeleteFAQ removes an FAQ. An FAQ that does not exist is no error.
func (s *Service) DeleteFAQ(ctx context.Context, request api.FaqDeletionExecutionDto, reporter callback.Reporter) (callback.Fields, error) {
	reporter.Progress(nil)
	ctx = vector.WithRetryBudget(ctx)
	owner := courseindex.FAQOwner(request.Settings.ArtemisBaseUrl, request.PyrisFaqWebhookDTO)
	release, err := s.locks.acquire(ctx, owner)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.db.EnsureSchema(ctx); err != nil {
		return nil, job.Failure(ctx, job.PurgeFailed, "Could not prepare the FAQ index.", err)
	}
	exists, err := s.db.HasCollection(ctx, vector.FAQs)
	if err == nil && exists {
		err = s.db.EnsureFAQCollection(ctx)
		if err == nil {
			err = s.purgeFAQ(ctx, owner, "")
		}
	}
	if err != nil {
		return nil, job.Failure(ctx, job.PurgeFailed, "Could not remove the FAQ.", err)
	}
	return nil, nil
}

// purgeFAQ deletes the rows of an FAQ except the one with keepID, which can be
// empty.
//
// Rows without an address are deleted as well. They were written before it was
// stored, so they can belong to any installation. Artemis sends its FAQs again
// if they are missing in the census.
func (s *Service) purgeFAQ(ctx context.Context, owner courseindex.Owner, keepID string) error {
	hasExactURLs := s.db.HasExactFAQBaseURLs()
	if hasExactURLs {
		filter := s.index().OwnerFilter(vector.FAQs, owner)
		if keepID != "" {
			filter = vector.And(filter, vector.IDNotIn([]string{keepID}))
		}
		if _, err := s.db.Delete(ctx, vector.FAQs, filter); err != nil {
			return err
		}
	}
	rows, err := s.db.Search(ctx, vector.FAQs, vector.Query{
		Filter: owner.Filter(), Limit: faqRowLimit, Properties: []string{"base_url"},
	})
	if err != nil {
		return err
	}
	if len(rows) == faqRowLimit {
		return fmt.Errorf("FAQ %d lookup reached the row limit", owner.UnitID)
	}
	var stale []string
	for _, row := range rows {
		if row.ID == keepID {
			continue
		}
		baseURL, _ := row.Properties["base_url"].(string)
		// An old collection cannot compare addresses exactly. The rows are
		// compared here instead of in the filter above.
		if baseURL == "" || (!hasExactURLs && baseURL == owner.BaseURL) {
			stale = append(stale, row.ID)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	_, err = s.db.Delete(ctx, vector.FAQs, vector.And(owner.Filter(), vector.IDIn(stale)))
	return err
}

// FAQExists reports whether an FAQ is stored.
func (s *Service) FAQExists(ctx context.Context, baseURL string, courseID, faqID int) (bool, error) {
	if err := s.db.EnsureSchema(ctx); err != nil {
		return false, err
	}
	exists, err := s.db.HasCollection(ctx, vector.FAQs)
	if err != nil || !exists {
		return false, err
	}
	owner := courseindex.Owner{BaseURL: baseURL, CourseID: courseID, UnitID: faqID, IsFAQ: true}
	rows, capped, err := s.index().Owned(ctx, vector.FAQs, owner, vector.Filter{}, faqRowLimit)
	if err == nil && len(rows) == 0 && capped {
		return false, fmt.Errorf("FAQ %d lookup reached the row limit", faqID)
	}
	return len(rows) > 0, err
}
