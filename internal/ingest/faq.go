package ingest

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/vector"
)

const faqRowLimit = 1000

func (s *Service) IngestFAQ(ctx context.Context, dto api.FaqIngestionPipelineExecutionDto, cb callback.Reporter) (callback.Fields, error) {
	ctx = vector.WithRetry(ctx)
	cb.Progress(nil)
	faq := dto.PyrisFaqWebhookDTO
	key := faqIdentity(dto.Settings.ArtemisBaseUrl, faq)
	// A delete or later update for this FAQ must wait for its current
	// embedding. Otherwise a slow ingest can recreate a just-deleted FAQ.
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.db.Ensure(ctx); err != nil {
		return nil, stableFailure(ctx, writeFailed, "Could not prepare the FAQ index.", err)
	}

	title, answer := api.Value(faq.QuestionTitle), api.Value(faq.QuestionAnswer)
	vectors, err := s.models.Embed(ctx, role(dto.Settings, "faq_ingestion_pipeline", "embedding"), []string{title + " : " + answer}, false)
	if err != nil {
		return nil, stableFailure(ctx, writeFailed, "Could not embed the FAQ content.", err)
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, callback.Failure(writeFailed, "Could not embed the FAQ content.", fmt.Errorf("invalid embedding count for a single FAQ"))
	}
	if err := s.db.EnsureFAQs(ctx); err != nil {
		return nil, stableFailure(ctx, writeFailed, "Could not prepare the FAQ index.", err)
	}

	id := uuid.NewString()
	object := vector.Object{
		ID:     id,
		Vector: vectors[0],
		Properties: map[string]any{
			"base_url": key.baseURL, "course_id": key.courseID, "faq_id": key.unitID,
			"question_title": title, "question_answer": answer,
			"course_name": api.Value(faq.CourseName), "course_description": api.Value(faq.CourseDescription),
		},
	}
	if api.Value(faq.ContentFingerprint) != "" {
		object.Properties["content_fingerprint"] = *faq.ContentFingerprint
	}
	if err := s.writeAndConfirm(ctx, vector.FAQs, []vector.Object{object}); err != nil {
		return nil, stableFailure(ctx, writeFailed, "Could not store the FAQ.", err)
	}
	if err := s.checkIndexedWrites(ctx, vector.FAQs, key, []vector.Object{object}); err != nil {
		return nil, stableFailure(ctx, writeFailed, "Could not verify the stored FAQ.", err)
	}
	if err := s.purgeFAQ(ctx, key, id); err != nil {
		return nil, stableFailure(ctx, purgeFailed, "Could not remove older FAQ rows.", err)
	}
	return nil, nil
}

func (s *Service) DeleteFAQ(ctx context.Context, dto api.FaqDeletionExecutionDto, cb callback.Reporter) (callback.Fields, error) {
	cb.Progress(nil)
	ctx = vector.WithRetry(ctx)
	key := faqIdentity(dto.Settings.ArtemisBaseUrl, dto.PyrisFaqWebhookDTO)
	release, err := s.locks.acquire(ctx, key)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.db.Ensure(ctx); err != nil {
		return nil, stableFailure(ctx, purgeFailed, "Could not prepare the FAQ index.", err)
	}
	exists, err := s.db.HasCollection(ctx, vector.FAQs)
	if err == nil && exists {
		err = s.db.EnsureFAQs(ctx)
		if err == nil {
			err = s.purgeFAQ(ctx, key, "")
		}
	}
	if err != nil {
		return nil, stableFailure(ctx, purgeFailed, "Could not remove the FAQ.", err)
	}
	return nil, nil
}

func (s *Service) purgeFAQ(ctx context.Context, key identity, keepID string) error {
	exact := s.db.FAQBaseURLExact()
	if exact {
		filter := s.scope(vector.FAQs, key)
		if keepID != "" {
			filter = vector.And(filter, vector.IDNotIn([]string{keepID}))
		}
		if _, err := s.db.Delete(ctx, vector.FAQs, filter); err != nil {
			return err
		}
	}
	rows, err := s.db.Search(ctx, vector.FAQs, vector.Query{
		Filter: key.filter(), Limit: faqRowLimit, Properties: []string{"base_url"},
	})
	if err != nil {
		return err
	}
	if len(rows) == faqRowLimit {
		return fmt.Errorf("FAQ %d lookup reached the row limit", key.unitID)
	}
	var stale []string
	for _, row := range rows {
		if row.ID == keepID {
			continue
		}
		baseURL, _ := row.Properties["base_url"].(string)
		if baseURL == "" || (!exact && baseURL == key.baseURL) {
			stale = append(stale, row.ID)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	_, err = s.db.Delete(ctx, vector.FAQs, vector.And(key.filter(), vector.IDIn(stale)))
	return err
}

func (s *Service) FAQExists(ctx context.Context, baseURL string, courseID, faqID int) (bool, error) {
	if err := s.db.Ensure(ctx); err != nil {
		return false, err
	}
	exists, err := s.db.HasCollection(ctx, vector.FAQs)
	if err != nil || !exists {
		return false, err
	}
	key := identity{baseURL: baseURL, courseID: courseID, unitID: faqID, faq: true}
	rows, capped, err := s.ownedRows(ctx, vector.FAQs, key, vector.Filter{}, faqRowLimit)
	if err == nil && len(rows) == 0 && capped {
		return false, fmt.Errorf("FAQ %d lookup reached the row limit", faqID)
	}
	return len(rows) > 0, err
}
