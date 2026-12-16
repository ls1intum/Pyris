package ingest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

func TestDockerAdoptsUnstampedLecture(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	m := &fakeModels{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	key := identity{baseURL: "https://legacy-" + uuid.NewString() + ".invalid", courseID: 36, lectureID: 37, unitID: 38}
	chunks := seedLegacyLecture(t, db, key)

	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: key.baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: key.courseID, LectureId: key.lectureID, LectureUnitId: key.unitID,
			PdfFile: api.Ptr(fixturePDF([]string{"Short legacy page"})), CourseLanguage: api.Ptr("en"),
			AttachmentVersion: api.Ptr(4), ContentFingerprint: api.Ptr("adopted"),
		},
	}
	report := &recordedProgress{}
	if _, err := svc.Lecture(ctx, req, report); err != nil {
		t.Fatalf("adopting unstamped rows: %v (%v)", err, errors.Unwrap(err))
	}
	if m.calls.Load() != 0 || m.embeds.Load() != 0 {
		t.Fatal("structurally unchanged unstamped rows required new model calls")
	}
	entry := assertCensus(t, svc, key.baseURL, key.courseID, "adopted")
	if entry.ChunkCount != 1 || entry.SegmentCount != 1 || api.Value(entry.PipelineVersion) != 1 {
		t.Fatalf("legacy adoption incorrectly changed the older index version: %#v", entry)
	}

	// Simulate provider filtering that leaves this re-ingestion with only a
	// short extract. The verified and higher-quality stored row must survive.
	m.chat = func(context.Context, llm.ChatRequest) (llm.ChatResult, error) {
		return llm.ChatResult{}, llm.ErrContentFiltered
	}
	req.PyrisLectureUnit.ForceReingest = api.Ptr(true)
	if _, err := svc.Lecture(ctx, req, report); err != nil {
		t.Fatalf("forced quality retention: %v (%v)", err, errors.Unwrap(err))
	}
	entry = assertCensus(t, svc, key.baseURL, key.courseID, "adopted")
	if api.Value(entry.QualityScore) != 1 || api.Value(entry.PipelineVersion) != PipelineVersion ||
		m.calls.Load() == 0 || m.embeds.Load() > 0 {
		t.Fatalf("quality regression was not rejected: %#v, chat %d, embeddings %d", entry, m.calls.Load(), m.embeds.Load())
	}
	if exists, err := db.Exists(ctx, vector.Lectures, chunks[0].ID); err != nil || !exists {
		t.Fatalf("previous high-quality PDF row was lost: %v %v", exists, err)
	}
}

func seedLegacyLecture(t *testing.T, db *vector.Client, key identity) []vector.Object {
	t.Helper()
	makeObject := func(properties map[string]any) vector.Object {
		owned := key.ownedProperties()
		for k, v := range properties {
			owned[k] = v
		}
		return vector.Object{ID: uuid.NewString(), Properties: owned, Vector: []float32{0.1, 0.2, 0.3}}
	}
	chunks := []vector.Object{makeObject(map[string]any{
		"page_number": 1, "display_page_number": 1, "attachment_version": 4,
		"course_language": "English", "page_text_content": strings.Repeat("Correct extraction from earlier Pyris. ", 10),
	})}
	segments := []vector.Object{makeObject(map[string]any{
		"page_number": 1, "display_page_number": 1, "segment_summary": "Existing legacy slide summary.",
	})}
	units := []vector.Object{makeObject(map[string]any{
		"lecture_unit_name": "Legacy unit", "lecture_unit_summary": "Existing legacy lecture summary.",
		"expected_chunk_counts": `{"1":1}`, "quality_score": 1.0, "quality_flags": "[]", "ingestion_pipeline_version": 1,
	})}
	for collection, rows := range map[string][]vector.Object{
		vector.Lectures: chunks, vector.LectureUnitSegments: segments, vector.LectureUnits: units,
	} {
		if err := db.Write(t.Context(), collection, rows); err != nil {
			t.Fatal(err)
		}
	}
	return chunks
}

func TestDockerLectureCancellationAndLatestMetadata(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := &fakeModels{}
	stem := uuid.NewString()
	key := identity{baseURL: "https://changing-" + stem + ".invalid", courseID: 51, lectureID: 52, unitID: 53}
	chunks := seedLegacyLecture(t, db, key)
	svc := &Service{cfg: &cfg, db: db, models: m}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: key.baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: key.courseID, LectureId: key.lectureID, LectureUnitId: key.unitID,
			PdfFile: api.Ptr(fixturePDF([]string{"New course material"})), CourseLanguage: api.Ptr("en"),
			AttachmentVersion: api.Ptr(5), ContentFingerprint: api.Ptr("new"),
			CourseName: api.Ptr("Old name from claim"),
		},
	}
	waitForVision := func(ctx context.Context) (<-chan struct{}, chan<- struct{}, <-chan error) {
		started, resume := make(chan struct{}), make(chan struct{})
		result := make(chan error, 1)
		var once sync.Once
		m.chat = func(ctx context.Context, args llm.ChatRequest) (llm.ChatResult, error) {
			if args.ResponseFormat != nil {
				once.Do(func() { close(started) })
				select {
				case <-ctx.Done():
					return llm.ChatResult{}, ctx.Err()
				case <-resume:
				}
			}
			return (&fakeModels{}).Chat(ctx, args)
		}
		go func() {
			_, err := svc.Lecture(ctx, req, &recordedProgress{})
			result <- err
		}()
		return started, resume, result
	}
	cancelled, cancel := context.WithCancel(t.Context())
	started, _, result := waitForVision(cancelled)
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("lecture stopped before vision: %v (%v)", err, errors.Unwrap(err))
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("no slide reached the model")
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled lecture returned %v", err)
	}
	if exists, err := db.Exists(t.Context(), vector.Lectures, chunks[0].ID); err != nil || !exists {
		t.Fatalf("cancelled lecture changed the old generation: %v %v", exists, err)
	}

	ctx, end := context.WithTimeout(t.Context(), 15*time.Second)
	defer end()
	started, resume, result := waitForVision(ctx)
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("lecture stopped before vision: %v (%v)", err, errors.Unwrap(err))
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	metadata := api.LectureUnitMetadataUpdateDTO{
		BaseUrl: key.baseURL, CourseId: key.courseID, LectureId: key.lectureID, LectureUnitId: key.unitID,
		CourseName: api.Ptr("New name from metadata webhook"),
	}
	if found, err := svc.Metadata(ctx, metadata); err != nil || !found {
		t.Fatalf("concurrent metadata webhook = %v %v", found, err)
	}
	future := time.Date(2045, 1, 2, 0, 0, 0, 0, time.UTC)
	slideVisibility := []api.SlideVisibilityDTO{{SlideNumber: 1, HiddenUntil: &future}}
	if found, err := svc.Visibility(ctx, api.LectureUnitVisibilityUpdateDTO{
		BaseUrl: key.baseURL, CourseId: key.courseID, LectureId: key.lectureID, LectureUnitId: key.unitID,
		Slides: &slideVisibility,
	}); err != nil || !found {
		t.Fatalf("concurrent visibility webhook = %v %v", found, err)
	}
	close(resume)
	if err := <-result; err != nil {
		t.Fatalf("lecture with concurrent updates: %v (%v)", err, errors.Unwrap(err))
	}
	unit, err := svc.readInitialUnit(t.Context(), key)
	if err != nil || unit.Properties["course_name"] != api.Value(metadata.CourseName) {
		t.Fatalf("concurrent metadata was overwritten: %#v %v", unit, err)
	}
	fresh, _, err := svc.ownedRows(t.Context(), vector.Lectures, key, vector.Filter{}, 100, "hidden_until")
	if err != nil || len(fresh) == 0 || !sameDate(fresh[0].Properties["hidden_until"], &future) {
		t.Fatalf("concurrent slide visibility was overwritten: %#v %v", fresh, err)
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
	m := &fakeModels{embed: func([]string) ([][]float32, error) {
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
		}, &recordedProgress{})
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
		}, &recordedProgress{})
		deleted <- err
	}()

	// Observe the wait on the same per-FAQ lock before allowing the write.
	key := faqIdentity(scope.ArtemisBaseUrl, faq)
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
