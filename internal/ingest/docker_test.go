package ingest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

type fakeModels struct {
	chat     func(context.Context, llm.ChatRequest) (llm.ChatResult, error)
	embed    func([]string) ([][]float32, error)
	whisper  func(context.Context, string) (llm.Transcript, error)
	calls    atomic.Int64
	visions  atomic.Int64
	embeds   atomic.Int64
	whispers atomic.Int64
}

func (m *fakeModels) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
	m.calls.Add(1)
	if req.ResponseFormat != nil {
		m.visions.Add(1)
	}
	if m.chat != nil {
		return m.chat(ctx, req)
	}
	switch {
	case req.Role.Name == "vision_chat":
		return llm.ChatResult{Text: "1"}, nil
	case req.ResponseFormat != nil:
		return llm.ChatResult{Text: `{"display_page_number":1,"academic_description":"This slide explains type systems."}`}, nil
	case req.Role.Pipeline == pdfPipeline:
		return llm.ChatResult{Text: strings.Repeat("Type systems ensure values have predictable behavior. ", 12)}, nil
	default:
		return llm.ChatResult{Text: "A verified summary of type systems."}, nil
	}
}

func (m *fakeModels) Embed(_ context.Context, _ llm.Role, texts []string, _ bool) ([][]float32, error) {
	m.embeds.Add(1)
	if m.embed != nil {
		return m.embed(texts)
	}
	embeddings := make([][]float32, len(texts))
	for i := range texts {
		embeddings[i] = []float32{1, 0.1, 0.2}
	}
	return embeddings, nil
}

func (m *fakeModels) Transcribe(ctx context.Context, path, _, _ string) (llm.Transcript, error) {
	m.whispers.Add(1)
	if m.whisper != nil {
		return m.whisper(ctx, path)
	}
	return llm.Transcript{}, errors.New("unexpected Whisper request")
}

type recordedProgress struct {
	mu          sync.Mutex
	progress    []callback.Fields
	checkpoints []callback.Fields
}

func (r *recordedProgress) Progress(fields callback.Fields) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.progress = append(r.progress, fields)
}
func (r *recordedProgress) Update(fields callback.Fields) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkpoints = append(r.checkpoints, fields)
	return true
}
func (r *recordedProgress) Delta(string, func(string) string)     {}
func (r *recordedProgress) ResetDelta()                           {}
func (r *recordedProgress) Flush()                                {}
func (r *recordedProgress) Command(callback.Fields) (bool, error) { return false, nil }

func dockerConfig(t *testing.T) config.Config {
	t.Helper()
	host := os.Getenv("PYRIS_TEST_INGEST_WEAVIATE_HOST")
	if host == "" {
		t.Skip("requires disposable Weaviate 1.37.9 in Docker")
	}
	port := func(key string) int {
		t.Helper()
		value, err := strconv.Atoi(os.Getenv(key))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	cfg := config.Defaults()
	cfg.Weaviate = config.Weaviate{
		Host: host, Port: port("PYRIS_TEST_INGEST_WEAVIATE_PORT"), GRPCPort: port("PYRIS_TEST_INGEST_WEAVIATE_GRPC_PORT"),
	}
	return cfg
}

func TestDockerFAQIsolation(t *testing.T) {
	cfg := dockerConfig(t)
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := &fakeModels{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	stem := uuid.NewString()
	baseURL, foreign := "https://artemis-"+stem+".example", "https://test.artemis-"+stem+".example"
	const course, faq = 2147483717, 2147483777
	identity := identity{baseURL: baseURL, courseID: course, unitID: faq, faq: true}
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
	m.embed = func([]string) ([][]float32, error) { return nil, errors.New("embedding unavailable") }
	p := &recordedProgress{}
	if _, err := svc.IngestFAQ(t.Context(), req, p); err == nil {
		t.Fatal("FAQ ingestion unexpectedly succeeded")
	}
	for _, old := range objects {
		if exists, err := db.Exists(t.Context(), vector.FAQs, old.ID); err != nil || !exists {
			t.Fatalf("FAQ row %s lost after failed ingestion: %v", old.ID, err)
		}
	}

	m.embed = nil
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
	rows, _, err := svc.ownedRows(t.Context(), vector.FAQs, identity, vector.Filter{}, 10, "question_answer")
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

func TestDockerLectureLifecycle(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	transport := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: transport})
	t.Cleanup(func() { _ = db.Close() })
	m := &fakeModels{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	stem := uuid.NewString()
	baseURL, foreignURL := "https://artemis-"+stem+".invalid", "https://staging.artemis-"+stem+".invalid"
	const course, lecture, unit = 2147483860, 2147483861, 2147483862
	segments := []api.TranscriptionSegmentDTO{
		{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)},
		{StartTime: 2, EndTime: 5, Text: "A concrete example.", SlideNumber: api.Ptr(1)},
	}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: course, LectureId: lecture, LectureUnitId: unit, CourseName: api.Ptr("Programming"),
			LectureName: api.Ptr("Type systems"), CourseLanguage: api.Ptr("de"), AttachmentVersion: api.Ptr(4),
			ContentFingerprint: api.Ptr("pdf-transcript-v1"), PdfFile: api.Ptr(fixturePDF([]string{"Types and programs", ""})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	report := &recordedProgress{}
	fields, err := svc.Lecture(t.Context(), req, report)
	if err != nil {
		t.Fatalf("first lecture ingestion: %v (%v)", err, errors.Unwrap(err))
	}
	display, ok := fields["displayPageNumbers"].([]int)
	if !ok || !slices.Equal(display, []int{1, 1}) {
		t.Fatalf("display pages = %#v", fields["displayPageNumbers"])
	}
	if len(report.progress) == 0 || report.progress[len(report.progress)-1]["stageName"] != "audit" {
		t.Fatalf("missing audit stage: %v", report.progress)
	}
	entry := assertCensus(t, svc, baseURL, course, "pdf-transcript-v1")
	if entry.ChunkCount < 2 || entry.TranscriptionCount != 1 || entry.SegmentCount != 2 ||
		entry.GenerationCount != 1 || entry.UnitRowCount != 1 || api.Value(entry.CourseLanguage) != "de" ||
		api.Value(entry.ChunkPageMax) != 2 || api.Value(entry.PipelineVersion) != PipelineVersion ||
		api.Value(entry.ExpectedChunkCount) != entry.ChunkCount {
		t.Fatalf("initial lecture census entry = %#v", entry)
	}

	beforeChat, beforeEmbed := m.calls.Load(), m.embeds.Load()
	if _, err := svc.Lecture(t.Context(), req, report); err != nil {
		t.Fatalf("unchanged replay: %v (%v)", err, errors.Unwrap(err))
	}
	if m.calls.Load() != beforeChat || m.embeds.Load() != beforeEmbed {
		t.Fatal("unchanged lecture called a model despite complete source and summary rows")
	}

	key := lectureIdentity(baseURL, req.PyrisLectureUnit)
	old, _, err := svc.ownedRows(t.Context(), vector.Lectures, key, vector.Filter{}, 100, "attachment_version")
	if err != nil || len(old) != entry.ChunkCount {
		t.Fatalf("old chunks: %d %v", len(old), err)
	}
	unitRows, _, err := svc.ownedRows(t.Context(), vector.LectureUnits, key, vector.Filter{}, 10, "lecture_unit_summary")
	if err != nil || len(unitRows) != 1 {
		t.Fatalf("indexed lecture unit rows: %v %v", unitRows, err)
	}
	oldUnit, err := db.Get(t.Context(), vector.LectureUnits, unitRows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.Metadata(t.Context(), api.LectureUnitMetadataUpdateDTO{
		BaseUrl: baseURL, CourseId: course, LectureId: lecture, LectureUnitId: unit,
		CourseName: api.Ptr("Updated name"), LectureName: req.PyrisLectureUnit.LectureName,
	}); err != nil || !ok {
		t.Fatalf("metadata update = %v %v", ok, err)
	}
	future := time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)
	slides := []api.SlideVisibilityDTO{{SlideNumber: 1, HiddenUntil: &future}}
	visibility := api.LectureUnitVisibilityUpdateDTO{
		BaseUrl: baseURL, CourseId: course, LectureId: lecture, LectureUnitId: unit, ReleaseDate: &future, Slides: &slides,
	}
	if ok, err := svc.Visibility(t.Context(), visibility); err != nil || !ok {
		t.Fatalf("visibility update = %v %v", ok, err)
	}
	patched, err := db.Get(t.Context(), vector.LectureUnits, unitRows[0].ID)
	if err != nil || patched.Properties["course_name"] != "Updated name" ||
		!slices.Equal(patched.Vectors["default"], oldUnit.Vectors["default"]) ||
		patched.Properties["lecture_unit_summary"] != oldUnit.Properties["lecture_unit_summary"] {
		t.Fatalf("partial update changed the summary or vector: %#v %v", patched, err)
	}
	if !sameDate(patched.Properties["release_date"], &future) {
		t.Fatalf("release date missing after update: %#v", patched.Properties)
	}

	foreign := req
	foreign.Settings.ArtemisBaseUrl = foreignURL
	foreign.PyrisLectureUnit.PdfFile = nil
	foreign.PyrisLectureUnit.ContentFingerprint = api.Ptr("foreign")
	if _, err := svc.Lecture(t.Context(), foreign, &recordedProgress{}); err != nil {
		t.Fatalf("ingest matching IDs from another instance: %v (%v)", err, errors.Unwrap(err))
	}

	replacement := req
	replacement.PyrisLectureUnit.AttachmentVersion = api.Ptr(5)
	replacement.PyrisLectureUnit.ContentFingerprint = api.Ptr("pdf-transcript-v2")
	transport.damagePages.Store(true)
	if _, err := svc.Lecture(t.Context(), replacement, &recordedProgress{}); err == nil ||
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
	if _, err := svc.Lecture(t.Context(), replacement, &recordedProgress{}); err == nil {
		t.Fatal("ingestion reported success after a unit-record write failure")
	}
	transport.rejectUnits.Store(false)
	visions := m.visions.Load()
	if _, err := svc.Lecture(t.Context(), replacement, &recordedProgress{}); err != nil {
		t.Fatalf("recovery ingestion: %v (%v)", err, errors.Unwrap(err))
	}
	if again := m.visions.Load() - visions; again != 0 {
		t.Errorf("the retry of a changed PDF interpreted %d finished slides again", again)
	}
	entry = assertCensus(t, svc, baseURL, course, "pdf-transcript-v2")
	if entry.GenerationCount != 1 || entry.UnitRowCount != 1 || api.Value(entry.ChunkVersionMin) != 5 {
		t.Fatalf("retry did not converge = %#v", entry)
	}
	rows, _, err := svc.ownedRows(t.Context(), vector.Lectures, key, vector.Equal("page_number", 1), 100, "hidden_until")
	if err != nil || len(rows) == 0 || !sameDate(rows[0].Properties["hidden_until"], &future) {
		t.Fatalf("re-ingestion changed the hidden slide: %#v %v", rows, err)
	}

	slides[0].HiddenUntil = nil
	visibility.ReleaseDate = nil
	if ok, err := svc.Visibility(t.Context(), visibility); err != nil || !ok {
		t.Fatalf("clearing visibility = %v %v", ok, err)
	}
	rows, _, err = svc.ownedRows(t.Context(), vector.Lectures, key, vector.Equal("page_number", 1), 100, "hidden_until")
	if err != nil || len(rows) == 0 || rows[0].Properties["hidden_until"] != nil {
		t.Fatalf("visibility clearing left a stale hidden timestamp: %#v %v", rows, err)
	}

	units, _, err := svc.ownedRows(t.Context(), vector.LectureUnits, key, vector.Filter{}, 2, "release_date")
	if err != nil || len(units) != 1 || units[0].Properties["release_date"] != nil {
		t.Fatalf("visibility clearing left a stale unit release date: %#v %v", units, err)
	}

	replacement.PyrisLectureUnit.PdfFile = nil
	replacement.PyrisLectureUnit.ContentFingerprint = api.Ptr("transcript-only")
	if _, err := svc.Lecture(t.Context(), replacement, &recordedProgress{}); err != nil {
		t.Fatalf("remove PDF attachment: %v (%v)", err, errors.Unwrap(err))
	}
	entry = assertCensus(t, svc, baseURL, course, "transcript-only")
	if entry.ChunkCount != 0 || entry.QualityScore != nil || entry.TranscriptionCount != 1 ||
		entry.SegmentCount != 1 || api.Value(entry.ExpectedChunkCount) != 0 {
		t.Fatalf("removing the PDF left stale content = %#v", entry)
	}
	if _, err := svc.DeleteLectures(t.Context(), api.LecturesDeletionExecutionDto{
		Settings: req.Settings, PyrisLectureUnits: []api.LectureUnitPageDTO{req.PyrisLectureUnit},
	}, &recordedProgress{}); err != nil {
		t.Fatal(err)
	}
	exists, err := svc.LectureExists(t.Context(), baseURL, course, lecture, unit)
	if err != nil || exists {
		t.Fatalf("lecture state after removal = %v %v", exists, err)
	}
	assertCensus(t, svc, foreignURL, course, "foreign")
}

// A model outage near the end of a run must not repeat the paid slide and
// transcript work, and the finished unit must not lose its quality record.
func TestDockerRetryReusesFinishedWork(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	m := &fakeModels{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	baseURL := "https://retry-" + uuid.NewString() + ".invalid"
	const course = 2147483871
	segments := []api.TranscriptionSegmentDTO{{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)}}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: course, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("first"), PdfFile: api.Ptr(fixturePDF([]string{"Types", "Programs"})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	for _, step := range []struct{ name, failing string }{
		{"transcript", transcriptPipeline},
		{"slide summary", "lecture_unit_segment_summary_pipeline"},
		{"unit summary", "lecture_unit_summary_pipeline"},
	} {
		t.Run(step.name, func(t *testing.T) {
			req.PyrisLectureUnit.LectureUnitId++
			for version, fingerprint := range []string{"first", "changed"} {
				req.PyrisLectureUnit.AttachmentVersion = api.Ptr(version + 1)
				req.PyrisLectureUnit.ContentFingerprint = api.Ptr(fingerprint)
				content := []string{"Types", "Programs"}[:2-version]
				req.PyrisLectureUnit.PdfFile = api.Ptr(fixturePDF(content))
				calls := make(map[string]int)
				var mu sync.Mutex
				failing := step.failing
				m.chat = func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
					mu.Lock()
					defer mu.Unlock()
					calls[request.Role.Pipeline]++
					if request.Role.Pipeline == failing {
						return llm.ChatResult{}, errors.New("model outage")
					}
					return (&fakeModels{}).Chat(ctx, request)
				}
				if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err == nil {
					t.Fatal("ingestion hid a model outage")
				}
				failing = ""
				clear(calls)
				if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err != nil {
					t.Fatalf("retry: %v (%v)", err, errors.Unwrap(err))
				}
				if calls[pdfPipeline] != 0 || step.failing != transcriptPipeline && calls[transcriptPipeline] != 0 {
					t.Errorf("%s run repeated finished work: %v", fingerprint, calls)
				}
				key := lectureIdentity(baseURL, req.PyrisLectureUnit)
				unit, err := svc.readInitialUnit(t.Context(), key)
				if err != nil {
					t.Fatal(err)
				}
				counts, known := parseChunkCounts(unit.Properties["expected_chunk_counts"])
				if !known || len(counts) != len(content) || unit.Properties["quality_score"] != 1.0 ||
					unit.Properties["ingestion_pipeline_version"] != PipelineVersion || unit.Properties["content_fingerprint"] != fingerprint {
					t.Errorf("%s run recorded %v", fingerprint, unit.Properties)
				}
				clear(calls)
				if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err != nil || len(calls) != 0 {
					t.Errorf("a finished unit is not recognized: %v, %v", calls, err)
				}
			}
		})
	}
}

// Every attempt here ends between two steps of the replacement. The next one
// must not take what it finds for a finished unit.
func TestDockerInterruptedReplacement(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	tr := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: tr})
	t.Cleanup(func() { _ = db.Close() })
	m := &fakeModels{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	segments := []api.TranscriptionSegmentDTO{{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)}}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://interrupted-" + uuid.NewString() + ".invalid"},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(fixturePDF([]string{"Types", "Programs"})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	key := lectureIdentity(req.Settings.ArtemisBaseUrl, req.PyrisLectureUnit)
	pages := func() []vector.Hit {
		t.Helper()
		rows, err := svc.mutationRows(t.Context(), vector.Lectures, key, vector.Filter{}, chunkProperties)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	run := func(failing string) error {
		m.chat = func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
			if request.Role.Pipeline == failing {
				return llm.ChatResult{}, errors.New("model outage")
			}
			return (&fakeModels{}).Chat(ctx, request)
		}
		_, err := svc.Lecture(t.Context(), req, &recordedProgress{})
		return err
	}

	// A chunk is missing, but every page has another one.
	tr.dropPage.Store(true)
	if err := run(""); err == nil {
		t.Fatal("a lost chunk was not noticed")
	}
	tr.dropPage.Store(false)
	partial := len(pages())
	if err := run(""); err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}
	if partial == 0 || len(pages()) != partial+1 {
		t.Fatalf("the retry accepted %d stored chunks as the complete deck, now %d", partial, len(pages()))
	}

	// The forced run improves the pages of a finished unit and then fails.
	const segmentPipeline = "lecture_unit_segment_summary_pipeline"
	req.PyrisLectureUnit.ForceReingest = api.Ptr(true)
	if run(segmentPipeline) == nil {
		t.Fatal("ingestion hid a model outage")
	}
	req.PyrisLectureUnit.ForceReingest = nil
	if got, err := svc.Census(t.Context(), key.baseURL, key.courseID); err != nil || got.Units[0].ContentFingerprint != nil {
		t.Errorf("Artemis takes the unfinished unit for current: %+v, %v", got.Units, err)
	}
	if run(segmentPipeline) == nil {
		t.Error("the retry kept summaries of the earlier pages")
	}
	if err := run(""); err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}

	// The instructor removed the PDF. It must disappear although the run fails.
	req.PyrisLectureUnit.PdfFile, req.PyrisLectureUnit.ContentFingerprint = nil, api.Ptr("v2")
	if run(segmentPipeline) == nil {
		t.Fatal("ingestion hid a model outage")
	}
	if rows := pages(); len(rows) != 0 {
		t.Errorf("%d chunks of the removed PDF are still searchable", len(rows))
	}
	if err := run(""); err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}
	assertCensus(t, svc, key.baseURL, key.courseID, "v2")
}

// The process can stop between two write batches. Every slide then has rows, but
// a slide with many chunks is incomplete.
func TestDockerInterruptedBatches(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	tr := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: tr})
	t.Cleanup(func() { _ = db.Close() })
	svc := &Service{cfg: &cfg, db: db, models: &fakeModels{chat: func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
		if request.Role.Pipeline == pdfPipeline && request.ResponseFormat == nil && request.Role.Name != "vision_chat" {
			return llm.ChatResult{Text: strings.Repeat("Type systems ensure values have predictable behavior. ", 1200)}, nil
		}
		return (&fakeModels{}).Chat(ctx, request)
	}}}
	segments := make([]api.TranscriptionSegmentDTO, 150)
	for i := range segments {
		segments[i] = api.TranscriptionSegmentDTO{StartTime: float64(i), EndTime: float64(i + 1), Text: fmt.Sprintf("Part %d.", i), SlideNumber: api.Ptr(i)}
	}
	for _, tc := range []struct {
		collection, class, marker string
		unfinished                any
	}{
		{vector.Lectures, `"class":"Lectures"`, "display_page_number", nil},
		{vector.LectureTranscriptions, `"class":"LectureTranscriptions"`, "content_fingerprint", "unfinished"},
	} {
		t.Run(tc.collection, func(t *testing.T) {
			unit := api.LectureUnitPageDTO{
				CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
				ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(fixturePDF([]string{"Types"})),
				Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
			}
			req := api.IngestionPipelineExecutionDto{
				Settings:         api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://batches-" + uuid.NewString() + ".invalid"},
				PyrisLectureUnit: unit,
			}
			key := lectureIdentity(req.Settings.ArtemisBaseUrl, unit)
			rows := func() (rows []vector.Hit, unfinished int) {
				t.Helper()
				rows, err := svc.mutationRows(t.Context(), tc.collection, key, vector.Filter{}, []string{"page_number", tc.marker})
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range rows {
					if row.Properties[tc.marker] == tc.unfinished {
						unfinished++
					}
				}
				return rows, unfinished
			}

			// The first batch holds one row, the second 100 rows.
			tr.class, tr.accept = tc.class, 2
			if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err == nil {
				t.Fatal("the rejected batch was not noticed")
			}
			tr.class = ""
			partial, unfinished := rows()
			if len(partial) != 101 || unfinished != 1 {
				t.Fatalf("%d rows, %d marked as unfinished", len(partial), unfinished)
			}
			if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err != nil {
				t.Fatalf("%v (%v)", err, errors.Unwrap(err))
			}
			if complete, unfinished := rows(); len(complete) <= len(partial) || unfinished != 0 {
				t.Errorf("the retry left %d rows, %d marked as unfinished", len(complete), unfinished)
			}
		})
	}
}

func TestDockerEmptySummaryKeepsTheUnit(t *testing.T) {
	cfg := dockerConfig(t)
	requireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	m := &fakeModels{chat: func(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		if strings.Contains(req.Role.Pipeline, "summary") {
			return llm.ChatResult{Text: " "}, nil
		}
		return (&fakeModels{}).Chat(ctx, req)
	}}
	svc := &Service{cfg: &cfg, db: db, models: m}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://empty-" + uuid.NewString() + ".invalid"},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(fixturePDF([]string{"Types"})),
		},
	}
	if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err != nil {
		t.Fatalf("an empty summary failed the unit: %v (%v)", err, errors.Unwrap(err))
	}
	m.chat = nil
	calls, visions := m.calls.Load(), m.visions.Load()
	if _, err := svc.Lecture(t.Context(), req, &recordedProgress{}); err != nil {
		t.Fatal(err)
	}
	if m.calls.Load() == calls || m.visions.Load() != visions {
		t.Error("the next run must repeat only the empty summaries")
	}
}

func assertCensus(t *testing.T, svc *Service, baseURL string, courseID int, expectedFingerprint string) api.IngestionCensusUnitDTO {
	t.Helper()
	got, err := svc.Census(t.Context(), baseURL, courseID)
	if err != nil || len(got.Units) != 1 || api.Value(got.Units[0].ContentFingerprint) != expectedFingerprint ||
		api.Value(got.CurrentPipelineVersion) != PipelineVersion || got.Truncated {
		t.Fatalf("lecture census = %#v %v", got, err)
	}
	return got.Units[0]
}

func requireCommand(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("requires %s on PATH", name)
	}
}

type rejectingWriteTransport struct {
	delegate    http.RoundTripper
	rejectUnits atomic.Bool
	damagePages atomic.Bool
	dropPage    atomic.Bool

	// Batches with this text are rejected after some are accepted.
	class  string
	accept int
}

func (tr *rejectingWriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if (tr.class != "" || tr.rejectUnits.Load() || tr.damagePages.Load() || tr.dropPage.Load()) && req.Method == http.MethodPost && req.URL.Path == "/v1/batch/objects" {
		body, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		if tr.class != "" && bytes.Contains(body, []byte(tr.class)) {
			if tr.accept--; tr.accept < 0 {
				return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"error":"rejected batch"}`))}, nil
			}
		}
		if tr.rejectUnits.Load() && bytes.Contains(body, []byte(`"class":"LectureUnits"`)) {
			return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"error":"rejected lecture unit" }`))}, nil
		}
		if (tr.damagePages.Load() || tr.dropPage.Load()) && bytes.Contains(body, []byte(`"class":"Lectures"`)) {
			var payload struct {
				Objects []vector.Object `json:"objects"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				return nil, err
			}
			if tr.dropPage.Load() {
				if n := len(payload.Objects); n > 1 {
					payload.Objects = payload.Objects[:n-1]
				}
			} else {
				payload.Objects[0].Properties["page_text_content"] = "mismatched content"
			}
			body, err = json.Marshal(payload)
			if err != nil {
				return nil, err
			}
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
	}
	return tr.delegate.RoundTrip(req)
}

func fixturePDF(contents []string) string {
	n := len(contents)
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>"}
	var kids strings.Builder
	for i := range n {
		fmt.Fprintf(&kids, "%d 0 R ", 4+i*2)
	}
	objects = append(objects, fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", n, kids.String()))
	objects = append(objects, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, text := range contents {
		stream := "BT /F1 14 Tf 30 180 Td (" + text + ") Tj ET"
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 240] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+i*2))
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, object := range objects {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return base64.StdEncoding.EncodeToString(pdf.Bytes())
}

// Browsers show a PDF with a missing resource or an unknown operator, and
// instructors do not notice the defect. A file without readable pages fails.
func TestDefectivePDF(t *testing.T) {
	requireCommand(t, "mutool")
	path := t.TempDir() + "/test.pdf"
	for _, defect := range []string{"/Missing gs", "/Missing Do", "/Missing cs 0.1 sc", "foo 1 2 bar", "1 0 0 ) rg"} {
		content := "Before) Tj ET " + defect + " BT /F1 14 Tf 30 80 Td (After"
		if err := decodePDF(path, fixturePDF([]string{"First", content, "Last"})); err != nil {
			t.Fatal(err)
		}
		pages, err := extractPDF(t.Context(), path)
		if err != nil || !slices.Equal(pages, []string{"First\n", "Before\nAfter\n", "Last\n"}) {
			t.Errorf("%s: %q, %v", defect, pages, err)
		}
		if image, err := renderPDFPage(t.Context(), path, 2); err != nil || len(image) == 0 {
			t.Errorf("%s: %v", defect, err)
		}
	}
	for name, content := range map[string]string{"empty": "", "truncated": "%PDF-1.4\n1 0 obj\n<<", "text": "no PDF"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if pages, err := extractPDF(t.Context(), path); err == nil {
			t.Errorf("%s file has pages %q", name, pages)
		}
	}
}

func TestMuPDFExtractionAndDimensions(t *testing.T) {
	requireCommand(t, "mutool")
	path := t.TempDir() + "/test.pdf"
	if err := decodePDF(path, fixturePDF([]string{"Algorithmus und Baum", "", "Programming"})); err != nil {
		t.Fatal(err)
	}
	got, err := extractPDF(t.Context(), path)
	if err != nil || !slices.Equal(got, []string{"Algorithmus und Baum\n", "", "Programming\n"}) {
		t.Fatalf("PyMuPDF-compatible extracted pages = %q %v", got, err)
	}
	encoded, err := renderPDFPage(t.Context(), path, 1)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	image, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || image.Width != 2000 || image.Height != 1200 {
		t.Fatalf("PDF rendering dimensions = %#v %v", image, err)
	}
}
