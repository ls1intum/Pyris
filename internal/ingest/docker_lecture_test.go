package ingest

// This file tests the life of a lecture unit with a real database and MuPDF.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

// TestDockerLectureLifecycle follows a unit through all requests: writing, the
// same content again without a model, new names, dates, a new PDF with failing
// writes, a removed PDF, and deletion. The same IDs in another installation
// stay as they are.
func TestDockerLectureLifecycle(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	transport := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: transport})
	t.Cleanup(func() { _ = db.Close() })
	models := &ingesttest.Models{}
	service := &Service{cfg: &cfg, db: db, models: models}
	suffix := uuid.NewString()
	baseURL, foreignURL := "https://artemis-"+suffix+".invalid", "https://staging.artemis-"+suffix+".invalid"
	const course, lecture, unit = 2147483860, 2147483861, 2147483862
	segments := []api.TranscriptionSegmentDTO{
		{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)},
		{StartTime: 2, EndTime: 5, Text: "A concrete example.", SlideNumber: api.Ptr(1)},
	}
	request := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: course, LectureId: lecture, LectureUnitId: unit, CourseName: api.Ptr("Programming"),
			LectureName: api.Ptr("Type systems"), CourseLanguage: api.Ptr("de"), AttachmentVersion: api.Ptr(4),
			ContentFingerprint: api.Ptr("pdf-transcript-v1"), PdfFile: api.Ptr(ingesttest.NewPDF([]string{"Types and programs", ""})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	reporter := &ingesttest.Reporter{}
	fields, err := service.IngestLecture(t.Context(), request, reporter)
	if err != nil {
		t.Fatalf("first lecture ingestion: %v (%v)", err, errors.Unwrap(err))
	}
	display, ok := fields["displayPageNumbers"].([]int)
	if !ok || !slices.Equal(display, []int{1, 1}) {
		t.Fatalf("display pages = %#v", fields["displayPageNumbers"])
	}
	if len(reporter.Frames) == 0 || reporter.Frames[len(reporter.Frames)-1]["stageName"] != "audit" {
		t.Fatalf("missing audit stage: %v", reporter.Frames)
	}
	entry := assertCensus(t, service, baseURL, course, "pdf-transcript-v1")
	if entry.ChunkCount < 2 || entry.TranscriptionCount != 1 || entry.SegmentCount != 2 ||
		entry.GenerationCount != 1 || entry.UnitRowCount != 1 || api.Value(entry.CourseLanguage) != "de" ||
		api.Value(entry.ChunkPageMax) != 2 || api.Value(entry.PipelineVersion) != slides.PipelineVersion ||
		api.Value(entry.ExpectedChunkCount) != entry.ChunkCount {
		t.Fatalf("initial lecture census entry = %#v", entry)
	}

	beforeChat, beforeEmbed := models.ChatCalls.Load(), models.EmbedCalls.Load()
	if _, err := service.IngestLecture(t.Context(), request, reporter); err != nil {
		t.Fatalf("unchanged replay: %v (%v)", err, errors.Unwrap(err))
	}
	if models.ChatCalls.Load() != beforeChat || models.EmbedCalls.Load() != beforeEmbed {
		t.Fatal("unchanged lecture called a model despite complete source and summary rows")
	}

	owner := courseindex.UnitOwner(baseURL, request.PyrisLectureUnit)
	old, _, err := service.index().Owned(t.Context(), vector.Lectures, owner, vector.Filter{}, 100, "attachment_version")
	if err != nil || len(old) != entry.ChunkCount {
		t.Fatalf("old chunks: %d %v", len(old), err)
	}
	unitRows, _, err := service.index().Owned(t.Context(), vector.LectureUnits, owner, vector.Filter{}, 10, "lecture_unit_summary")
	if err != nil || len(unitRows) != 1 {
		t.Fatalf("indexed lecture unit rows: %v %v", unitRows, err)
	}
	oldUnit, err := db.Get(t.Context(), vector.LectureUnits, unitRows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := service.UpdateMetadata(t.Context(), api.LectureUnitMetadataUpdateDTO{
		BaseUrl: baseURL, CourseId: course, LectureId: lecture, LectureUnitId: unit,
		CourseName: api.Ptr("Updated name"), LectureName: request.PyrisLectureUnit.LectureName,
	}); err != nil || !ok {
		t.Fatalf("metadata update = %v %v", ok, err)
	}
	future := time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)
	slideDates := []api.SlideVisibilityDTO{{SlideNumber: 1, HiddenUntil: &future}}
	visibility := api.LectureUnitVisibilityUpdateDTO{
		BaseUrl: baseURL, CourseId: course, LectureId: lecture, LectureUnitId: unit, ReleaseDate: &future, Slides: &slideDates,
	}
	if ok, err := service.UpdateVisibility(t.Context(), visibility); err != nil || !ok {
		t.Fatalf("visibility update = %v %v", ok, err)
	}
	patched, err := db.Get(t.Context(), vector.LectureUnits, unitRows[0].ID)
	if err != nil || patched.Properties["course_name"] != "Updated name" ||
		!slices.Equal(patched.Vectors["default"], oldUnit.Vectors["default"]) ||
		patched.Properties["lecture_unit_summary"] != oldUnit.Properties["lecture_unit_summary"] {
		t.Fatalf("partial update changed the summary or vector: %#v %v", patched, err)
	}
	if !courseindex.SameDate(patched.Properties["release_date"], &future) {
		t.Fatalf("release date missing after update: %#v", patched.Properties)
	}

	foreign := request
	foreign.Settings.ArtemisBaseUrl = foreignURL
	foreign.PyrisLectureUnit.PdfFile = nil
	foreign.PyrisLectureUnit.ContentFingerprint = api.Ptr("foreign")
	if _, err := service.IngestLecture(t.Context(), foreign, &ingesttest.Reporter{}); err != nil {
		t.Fatalf("ingest matching IDs from another instance: %v (%v)", err, errors.Unwrap(err))
	}

	replacement := request
	replacement.PyrisLectureUnit.AttachmentVersion = api.Ptr(5)
	replacement.PyrisLectureUnit.ContentFingerprint = api.Ptr("pdf-transcript-v2")
	transport.damagePages.Store(true)
	if _, err := service.IngestLecture(t.Context(), replacement, &ingesttest.Reporter{}); err == nil ||
		!strings.Contains(fmt.Sprint(errors.Unwrap(err)), "did not index page_text_content") {
		t.Fatalf("ingestion accepted a write whose indexed text differed: %v (%v)", err, errors.Unwrap(err))
	}
	for _, row := range old {
		if exists, err := db.Exists(t.Context(), vector.Lectures, row.ID); err != nil || !exists {
			t.Fatalf("a successful but damaged write purged prior content: %v", err)
		}
	}
	transport.damagePages.Store(false)
	transport.rejectUnits.Store(true)
	if _, err := service.IngestLecture(t.Context(), replacement, &ingesttest.Reporter{}); err == nil {
		t.Fatal("ingestion reported success after a unit-record write failure")
	}
	transport.rejectUnits.Store(false)
	visions := models.VisionCalls.Load()
	if _, err := service.IngestLecture(t.Context(), replacement, &ingesttest.Reporter{}); err != nil {
		t.Fatalf("recovery ingestion: %v (%v)", err, errors.Unwrap(err))
	}
	if again := models.VisionCalls.Load() - visions; again != 0 {
		t.Errorf("the retry of a changed PDF interpreted %d finished slides again", again)
	}
	entry = assertCensus(t, service, baseURL, course, "pdf-transcript-v2")
	if entry.GenerationCount != 1 || entry.UnitRowCount != 1 || api.Value(entry.ChunkVersionMin) != 5 {
		t.Fatalf("retry did not converge = %#v", entry)
	}
	rows, _, err := service.index().Owned(t.Context(), vector.Lectures, owner, vector.Equal("page_number", 1), 100, "hidden_until")
	if err != nil || len(rows) == 0 || !courseindex.SameDate(rows[0].Properties["hidden_until"], &future) {
		t.Fatalf("re-ingestion changed the hidden slide: %#v %v", rows, err)
	}

	slideDates[0].HiddenUntil = nil
	visibility.ReleaseDate = nil
	if ok, err := service.UpdateVisibility(t.Context(), visibility); err != nil || !ok {
		t.Fatalf("clearing visibility = %v %v", ok, err)
	}
	rows, _, err = service.index().Owned(t.Context(), vector.Lectures, owner, vector.Equal("page_number", 1), 100, "hidden_until")
	if err != nil || len(rows) == 0 || rows[0].Properties["hidden_until"] != nil {
		t.Fatalf("visibility clearing left a stale hidden timestamp: %#v %v", rows, err)
	}

	units, _, err := service.index().Owned(t.Context(), vector.LectureUnits, owner, vector.Filter{}, 2, "release_date")
	if err != nil || len(units) != 1 || units[0].Properties["release_date"] != nil {
		t.Fatalf("visibility clearing left a stale unit release date: %#v %v", units, err)
	}

	replacement.PyrisLectureUnit.PdfFile = nil
	replacement.PyrisLectureUnit.ContentFingerprint = api.Ptr("transcript-only")
	if _, err := service.IngestLecture(t.Context(), replacement, &ingesttest.Reporter{}); err != nil {
		t.Fatalf("remove PDF attachment: %v (%v)", err, errors.Unwrap(err))
	}
	entry = assertCensus(t, service, baseURL, course, "transcript-only")
	if entry.ChunkCount != 0 || entry.QualityScore != nil || entry.TranscriptionCount != 1 ||
		entry.SegmentCount != 1 || api.Value(entry.ExpectedChunkCount) != 0 {
		t.Fatalf("removing the PDF left stale content = %#v", entry)
	}
	if _, err := service.DeleteLectures(t.Context(), api.LecturesDeletionExecutionDto{
		Settings: request.Settings, PyrisLectureUnits: []api.LectureUnitPageDTO{request.PyrisLectureUnit},
	}, &ingesttest.Reporter{}); err != nil {
		t.Fatal(err)
	}
	exists, err := service.LectureExists(t.Context(), baseURL, course, lecture, unit)
	if err != nil || exists {
		t.Fatalf("lecture state after removal = %v %v", exists, err)
	}
	assertCensus(t, service, foreignURL, course, "foreign")
}

// TestDockerAdoptsUnstampedLecture makes sure that a unit of the Python service
// without a fingerprint is accepted without a model, and that a forced run does
// not replace good text by worse text.
func TestDockerAdoptsUnstampedLecture(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	models := &ingesttest.Models{}
	service := &Service{cfg: &cfg, db: db, models: models}
	owner := courseindex.Owner{BaseURL: "https://legacy-" + uuid.NewString() + ".invalid", CourseID: 36, LectureID: 37, UnitID: 38}
	chunks := seedLegacyLecture(t, db, owner)

	request := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: owner.BaseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: owner.CourseID, LectureId: owner.LectureID, LectureUnitId: owner.UnitID,
			PdfFile: api.Ptr(ingesttest.NewPDF([]string{"Short legacy page"})), CourseLanguage: api.Ptr("en"),
			AttachmentVersion: api.Ptr(4), ContentFingerprint: api.Ptr("adopted"),
		},
	}
	reporter := &ingesttest.Reporter{}
	if _, err := service.IngestLecture(ctx, request, reporter); err != nil {
		t.Fatalf("adopting unstamped rows: %v (%v)", err, errors.Unwrap(err))
	}
	if models.ChatCalls.Load() != 0 || models.EmbedCalls.Load() != 0 {
		t.Fatal("structurally unchanged unstamped rows required new model calls")
	}
	entry := assertCensus(t, service, owner.BaseURL, owner.CourseID, "adopted")
	if entry.ChunkCount != 1 || entry.SegmentCount != 1 || api.Value(entry.PipelineVersion) != 1 {
		t.Fatalf("legacy adoption incorrectly changed the older index version: %#v", entry)
	}

	// Simulate provider filtering that leaves this re-ingestion with only a
	// short extract. The verified and higher-quality stored row must survive.
	models.OnChat = func(context.Context, llm.ChatRequest) (llm.ChatResult, error) {
		return llm.ChatResult{}, llm.ErrContentFiltered
	}
	request.PyrisLectureUnit.ForceReingest = api.Ptr(true)
	if _, err := service.IngestLecture(ctx, request, reporter); err != nil {
		t.Fatalf("forced quality retention: %v (%v)", err, errors.Unwrap(err))
	}
	entry = assertCensus(t, service, owner.BaseURL, owner.CourseID, "adopted")
	if api.Value(entry.QualityScore) != 1 || api.Value(entry.PipelineVersion) != slides.PipelineVersion ||
		models.ChatCalls.Load() == 0 || models.EmbedCalls.Load() > 0 {
		t.Fatalf("quality regression was not rejected: %#v, chat %d, embeddings %d", entry, models.ChatCalls.Load(), models.EmbedCalls.Load())
	}
	if exists, err := db.Exists(ctx, vector.Lectures, chunks[0].ID); err != nil || !exists {
		t.Fatalf("previous high-quality PDF row was lost: %v %v", exists, err)
	}
}

// seedLegacyLecture writes a complete unit as an old version did, without a
// fingerprint and a run ID. It returns the chunks of its slide.
func seedLegacyLecture(t *testing.T, db *vector.Client, owner courseindex.Owner) []vector.Object {
	t.Helper()
	makeObject := func(properties map[string]any) vector.Object {
		rowProperties := owner.Properties()
		for name, value := range properties {
			rowProperties[name] = value
		}
		return vector.Object{ID: uuid.NewString(), Properties: rowProperties, Vector: []float32{0.1, 0.2, 0.3}}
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

// TestDockerLectureCancellationAndLatestMetadata makes sure that a canceled job
// changes nothing, and that names and dates that arrive during a job are not
// overwritten.
func TestDockerLectureCancellationAndLatestMetadata(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	models := &ingesttest.Models{}
	suffix := uuid.NewString()
	owner := courseindex.Owner{BaseURL: "https://changing-" + suffix + ".invalid", CourseID: 51, LectureID: 52, UnitID: 53}
	chunks := seedLegacyLecture(t, db, owner)
	service := &Service{cfg: &cfg, db: db, models: models}
	request := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: owner.BaseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: owner.CourseID, LectureId: owner.LectureID, LectureUnitId: owner.UnitID,
			PdfFile: api.Ptr(ingesttest.NewPDF([]string{"New course material"})), CourseLanguage: api.Ptr("en"),
			AttachmentVersion: api.Ptr(5), ContentFingerprint: api.Ptr("new"),
			CourseName: api.Ptr("Old name from claim"),
		},
	}
	waitForVision := func(ctx context.Context) (<-chan struct{}, chan<- struct{}, <-chan error) {
		started, resume := make(chan struct{}), make(chan struct{})
		result := make(chan error, 1)
		var once sync.Once
		models.OnChat = func(ctx context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			if modelRequest.ResponseFormat != nil {
				once.Do(func() { close(started) })
				select {
				case <-ctx.Done():
					return llm.ChatResult{}, ctx.Err()
				case <-resume:
				}
			}
			return (&ingesttest.Models{}).Chat(ctx, modelRequest)
		}
		go func() {
			_, err := service.IngestLecture(ctx, request, &ingesttest.Reporter{})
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
		BaseUrl: owner.BaseURL, CourseId: owner.CourseID, LectureId: owner.LectureID, LectureUnitId: owner.UnitID,
		CourseName: api.Ptr("New name from metadata webhook"),
	}
	if found, err := service.UpdateMetadata(ctx, metadata); err != nil || !found {
		t.Fatalf("concurrent metadata webhook = %v %v", found, err)
	}
	future := time.Date(2045, 1, 2, 0, 0, 0, 0, time.UTC)
	slideVisibility := []api.SlideVisibilityDTO{{SlideNumber: 1, HiddenUntil: &future}}
	if found, err := service.UpdateVisibility(ctx, api.LectureUnitVisibilityUpdateDTO{
		BaseUrl: owner.BaseURL, CourseId: owner.CourseID, LectureId: owner.LectureID, LectureUnitId: owner.UnitID,
		Slides: &slideVisibility,
	}); err != nil || !found {
		t.Fatalf("concurrent visibility webhook = %v %v", found, err)
	}
	close(resume)
	if err := <-result; err != nil {
		t.Fatalf("lecture with concurrent updates: %v (%v)", err, errors.Unwrap(err))
	}
	unit, err := service.readStoredUnit(t.Context(), owner)
	if err != nil || unit.Properties["course_name"] != api.Value(metadata.CourseName) {
		t.Fatalf("concurrent metadata was overwritten: %#v %v", unit, err)
	}
	fresh, _, err := service.index().Owned(t.Context(), vector.Lectures, owner, vector.Filter{}, 100, "hidden_until")
	if err != nil || len(fresh) == 0 || !courseindex.SameDate(fresh[0].Properties["hidden_until"], &future) {
		t.Fatalf("concurrent slide visibility was overwritten: %#v %v", fresh, err)
	}
}
