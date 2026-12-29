package ingest

// This file tests FAQs with a real database.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
	"github.com/ls1intum/Pyris/internal/vector"
)

// TestDockerFAQIsolation protects the replacement of an FAQ: a failure keeps
// the old rows, a success removes them together with rows without an address,
// and the same ID in another installation is not touched.
func TestDockerFAQIsolation(t *testing.T) {
	cfg := dockerConfig(t)
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	models := &ingesttest.Models{}
	service := &Service{cfg: &cfg, db: db, models: models}
	suffix := uuid.NewString()
	baseURL, foreign := "https://artemis-"+suffix+".example", "https://test.artemis-"+suffix+".example"
	const course, faq = 2147483717, 2147483777
	identity := courseindex.Owner{BaseURL: baseURL, CourseID: course, UnitID: faq, IsFAQ: true}
	makeRow := func(url, stamp string) vector.Object {
		properties := map[string]any{"course_id": course, "faq_id": faq, "question_title": "How does indexing work?"}
		if url != "" {
			properties["base_url"] = url
		}
		if stamp != "" {
			properties["content_fingerprint"] = stamp
		}
		return vector.Object{ID: uuid.NewString(), Properties: properties, Vector: []float32{1, 0, 0}}
	}
	objects := []vector.Object{
		makeRow("", ""), makeRow(baseURL, "old-a"), makeRow(baseURL, "old-b"), makeRow(foreign, "foreign"),
	}
	if err := db.Write(t.Context(), vector.FAQs, objects); err != nil {
		t.Fatal(err)
	}
	census, err := service.FAQCensus(t.Context(), baseURL)
	if err != nil || len(census.Faqs) != 1 || census.Faqs[0].LegacyRowCount != 1 ||
		census.Faqs[0].OwnedRowCount != 2 || census.Faqs[0].OwnedFingerprint != nil {
		t.Fatalf("initial FAQ census = %#v %v", census, err)
	}

	request := api.FaqIngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisFaqWebhookDTO: api.FaqDTO{
			CourseId: course, FaqId: faq, QuestionTitle: api.Ptr("New question"), ContentFingerprint: api.Ptr("new-stamp"),
		},
	}
	models.OnEmbed = func([]string) ([][]float32, error) { return nil, errors.New("embedding unavailable") }
	reporter := &ingesttest.Reporter{}
	if _, err := service.IngestFAQ(t.Context(), request, reporter); err == nil {
		t.Fatal("FAQ ingestion unexpectedly succeeded")
	}
	for _, old := range objects {
		if exists, err := db.Exists(t.Context(), vector.FAQs, old.ID); err != nil || !exists {
			t.Fatalf("FAQ row %s lost after failed ingestion: %v", old.ID, err)
		}
	}

	models.OnEmbed = nil
	if _, err := service.IngestFAQ(t.Context(), request, reporter); err != nil {
		t.Fatal(err)
	}
	census, err = service.FAQCensus(t.Context(), baseURL)
	if err != nil || len(census.Faqs) != 1 || census.Faqs[0].LegacyRowCount != 0 ||
		census.Faqs[0].OwnedRowCount != 1 || api.Value(census.Faqs[0].OwnedFingerprint) != "new-stamp" {
		t.Fatalf("replacement FAQ census = %#v %v", census, err)
	}
	found, err := service.FAQExists(t.Context(), baseURL, course, faq)
	if err != nil || !found {
		t.Fatalf("FAQ state after ingestion = %v %v", found, err)
	}
	rows, _, err := service.index().Owned(t.Context(), vector.FAQs, identity, vector.Filter{}, 10, "question_answer")
	if err != nil || len(rows) != 1 || rows[0].Properties["question_answer"] != "" {
		t.Fatalf("optional FAQ answer was not indexed: %#v %v", rows, err)
	}
	if _, err := service.DeleteFAQ(t.Context(), api.FaqDeletionExecutionDto{
		Settings: request.Settings, PyrisFaqWebhookDTO: request.PyrisFaqWebhookDTO,
	}, reporter); err != nil {
		t.Fatal(err)
	}
	found, err = service.FAQExists(t.Context(), baseURL, course, faq)
	if err != nil || found {
		t.Fatalf("deleted FAQ still exists: %v %v", found, err)
	}
	found, err = service.FAQExists(t.Context(), foreign, course, faq)
	if err != nil || !found {
		t.Fatalf("deleting an FAQ affected another instance: %v %v", found, err)
	}
}

// TestDockerFAQDeletionWaitsForEarlierIngestion makes sure that a deleted FAQ
// does not come back because an older request was still waiting for the model.
func TestDockerFAQDeletionWaitsForEarlierIngestion(t *testing.T) {
	cfg := dockerConfig(t)
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	scope := api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://faq-race-" + uuid.NewString() + ".invalid"}
	faq := api.FaqDTO{CourseId: 31, FaqId: 42, QuestionTitle: api.Ptr("Example")}
	started, completed := make(chan struct{}), make(chan struct{})
	var once sync.Once
	complete := func() { once.Do(func() { close(completed) }) }
	t.Cleanup(complete)
	models := &ingesttest.Models{OnEmbed: func([]string) ([][]float32, error) {
		close(started)
		<-completed
		return [][]float32{{1, 0.1, 0.2}}, nil
	}}
	service := &Service{cfg: &cfg, db: db, models: models}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	inserted := make(chan error, 1)
	go func() {
		_, err := service.IngestFAQ(ctx, api.FaqIngestionPipelineExecutionDto{
			Settings: scope, PyrisFaqWebhookDTO: faq,
		}, &ingesttest.Reporter{})
		inserted <- err
	}()
	select {
	case <-started:
	case err := <-inserted:
		t.Fatalf("ingest failed before embedding: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	deleted := make(chan error, 1)
	go func() {
		_, err := service.DeleteFAQ(ctx, api.FaqDeletionExecutionDto{
			Settings: scope, PyrisFaqWebhookDTO: faq,
		}, &ingesttest.Reporter{})
		deleted <- err
	}()

	// Observe the wait on the same per-FAQ lock before allowing the write.
	owner := courseindex.FAQOwner(scope.ArtemisBaseUrl, faq)
	for {
		service.locks.mu.Lock()
		waiting := service.locks.entries[owner] != nil && service.locks.entries[owner].users == 2
		service.locks.mu.Unlock()
		if waiting {
			break
		}
		select {
		case err := <-deleted:
			t.Fatalf("delete overtook earlier ingestion: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	complete()
	if err := <-inserted; err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if found, err := service.FAQExists(ctx, scope.ArtemisBaseUrl, faq.CourseId, faq.FaqId); err != nil || found {
		t.Fatalf("earlier ingestion resurrected a deleted FAQ: %v %v", found, err)
	}
}
