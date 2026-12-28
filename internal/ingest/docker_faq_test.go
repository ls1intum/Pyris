package ingest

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

func TestDockerFAQIsolation(t *testing.T) {
	cfg := dockerConfig(t)
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := &ingesttest.Models{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	stem := uuid.NewString()
	baseURL, foreign := "https://artemis-"+stem+".example", "https://test.artemis-"+stem+".example"
	const course, faq = 2147483717, 2147483777
	identity := courseindex.Owner{BaseURL: baseURL, CourseID: course, UnitID: faq, IsFAQ: true}
	makeRow := func(url, stamp string) vector.Object {
		props := map[string]any{"course_id": course, "faq_id": faq, "question_title": "How does indexing work?"}
		if url != "" {
			props["base_url"] = url
		}
		if stamp != "" {
			props["content_fingerprint"] = stamp
		}
		return vector.Object{ID: uuid.NewString(), Properties: props, Vector: []float32{1, 0, 0}}
	}
	objects := []vector.Object{
		makeRow("", ""), makeRow(baseURL, "old-a"), makeRow(baseURL, "old-b"), makeRow(foreign, "foreign"),
	}
	if err := db.Write(t.Context(), vector.FAQs, objects); err != nil {
		t.Fatal(err)
	}
	census, err := svc.FAQCensus(t.Context(), baseURL)
	if err != nil || len(census.Faqs) != 1 || census.Faqs[0].LegacyRowCount != 1 ||
		census.Faqs[0].OwnedRowCount != 2 || census.Faqs[0].OwnedFingerprint != nil {
		t.Fatalf("initial FAQ census = %#v %v", census, err)
	}

	req := api.FaqIngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisFaqWebhookDTO: api.FaqDTO{
			CourseId: course, FaqId: faq, QuestionTitle: api.Ptr("New question"), ContentFingerprint: api.Ptr("new-stamp"),
		},
	}
	m.OnEmbed = func([]string) ([][]float32, error) { return nil, errors.New("embedding unavailable") }
	p := &ingesttest.Reporter{}
	if _, err := svc.IngestFAQ(t.Context(), req, p); err == nil {
		t.Fatal("FAQ ingestion unexpectedly succeeded")
	}
	for _, old := range objects {
		if exists, err := db.Exists(t.Context(), vector.FAQs, old.ID); err != nil || !exists {
			t.Fatalf("FAQ row %s lost after failed ingestion: %v", old.ID, err)
		}
	}

	m.OnEmbed = nil
	if _, err := svc.IngestFAQ(t.Context(), req, p); err != nil {
		t.Fatal(err)
	}
	census, err = svc.FAQCensus(t.Context(), baseURL)
	if err != nil || len(census.Faqs) != 1 || census.Faqs[0].LegacyRowCount != 0 ||
		census.Faqs[0].OwnedRowCount != 1 || api.Value(census.Faqs[0].OwnedFingerprint) != "new-stamp" {
		t.Fatalf("replacement FAQ census = %#v %v", census, err)
	}
	found, err := svc.FAQExists(t.Context(), baseURL, course, faq)
	if err != nil || !found {
		t.Fatalf("FAQ state after ingestion = %v %v", found, err)
	}
	rows, _, err := svc.index().Owned(t.Context(), vector.FAQs, identity, vector.Filter{}, 10, "question_answer")
	if err != nil || len(rows) != 1 || rows[0].Properties["question_answer"] != "" {
		t.Fatalf("optional FAQ answer was not indexed: %#v %v", rows, err)
	}
	if _, err := svc.DeleteFAQ(t.Context(), api.FaqDeletionExecutionDto{
		Settings: req.Settings, PyrisFaqWebhookDTO: req.PyrisFaqWebhookDTO,
	}, p); err != nil {
		t.Fatal(err)
	}
	found, err = svc.FAQExists(t.Context(), baseURL, course, faq)
	if err != nil || found {
		t.Fatalf("deleted FAQ still exists: %v %v", found, err)
	}
	found, err = svc.FAQExists(t.Context(), foreign, course, faq)
	if err != nil || !found {
		t.Fatalf("deleting an FAQ affected another instance: %v %v", found, err)
	}
}

func TestDockerFAQDeletionWaitsForEarlierIngestion(t *testing.T) {
	cfg := dockerConfig(t)
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	scope := api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://faq-race-" + uuid.NewString() + ".invalid"}
	faq := api.FaqDTO{CourseId: 31, FaqId: 42, QuestionTitle: api.Ptr("Example")}
	started, completed := make(chan struct{}), make(chan struct{})
	var once sync.Once
	complete := func() { once.Do(func() { close(completed) }) }
	t.Cleanup(complete)
	m := &ingesttest.Models{OnEmbed: func([]string) ([][]float32, error) {
		close(started)
		<-completed
		return [][]float32{{1, 0.1, 0.2}}, nil
	}}
	svc := &Service{cfg: &cfg, db: db, models: m}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	inserted := make(chan error, 1)
	go func() {
		_, err := svc.IngestFAQ(ctx, api.FaqIngestionPipelineExecutionDto{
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
		_, err := svc.DeleteFAQ(ctx, api.FaqDeletionExecutionDto{
			Settings: scope, PyrisFaqWebhookDTO: faq,
		}, &ingesttest.Reporter{})
		deleted <- err
	}()

	// Observe the wait on the same per-FAQ lock before allowing the write.
	key := courseindex.FAQOwner(scope.ArtemisBaseUrl, faq)
	for {
		svc.locks.mu.Lock()
		waiting := svc.locks.entries[key] != nil && svc.locks.entries[key].users == 2
		svc.locks.mu.Unlock()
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
	if found, err := svc.FAQExists(ctx, scope.ArtemisBaseUrl, faq.CourseId, faq.FaqId); err != nil || found {
		t.Fatalf("earlier ingestion resurrected a deleted FAQ: %v %v", found, err)
	}
}
