package ingest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

// A model outage near the end of a run must not repeat the paid slide and
// transcript work, and the finished unit must not lose its quality record.
func TestDockerRetryReusesFinishedWork(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	m := &ingesttest.Models{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	baseURL := "https://retry-" + uuid.NewString() + ".invalid"
	const course = 2147483871
	segments := []api.TranscriptionSegmentDTO{{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)}}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: course, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("first"), PdfFile: api.Ptr(ingesttest.PDF([]string{"Types", "Programs"})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	for _, step := range []struct{ name, failing string }{
		{"transcript", job.TranscriptPipeline},
		{"slide summary", "lecture_unit_segment_summary_pipeline"},
		{"unit summary", "lecture_unit_summary_pipeline"},
	} {
		t.Run(step.name, func(t *testing.T) {
			req.PyrisLectureUnit.LectureUnitId++
			for version, fingerprint := range []string{"first", "changed"} {
				req.PyrisLectureUnit.AttachmentVersion = api.Ptr(version + 1)
				req.PyrisLectureUnit.ContentFingerprint = api.Ptr(fingerprint)
				content := []string{"Types", "Programs"}[:2-version]
				req.PyrisLectureUnit.PdfFile = api.Ptr(ingesttest.PDF(content))
				calls := make(map[string]int)
				var mu sync.Mutex
				failing := step.failing
				m.OnChat = func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
					mu.Lock()
					defer mu.Unlock()
					calls[request.Role.Pipeline]++
					if request.Role.Pipeline == failing {
						return llm.ChatResult{}, errors.New("model outage")
					}
					return (&ingesttest.Models{}).Chat(ctx, request)
				}
				if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err == nil {
					t.Fatal("ingestion hid a model outage")
				}
				failing = ""
				clear(calls)
				if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err != nil {
					t.Fatalf("retry: %v (%v)", err, errors.Unwrap(err))
				}
				if calls[job.SlidePipeline] != 0 || step.failing != job.TranscriptPipeline && calls[job.TranscriptPipeline] != 0 {
					t.Errorf("%s run repeated finished work: %v", fingerprint, calls)
				}
				key := courseindex.UnitOwner(baseURL, req.PyrisLectureUnit)
				unit, err := svc.readInitialUnit(t.Context(), key)
				if err != nil {
					t.Fatal(err)
				}
				counts, known := slides.ParseChunkCounts(unit.Properties["expected_chunk_counts"])
				if !known || len(counts) != len(content) || unit.Properties["quality_score"] != 1.0 ||
					unit.Properties["ingestion_pipeline_version"] != slides.PipelineVersion || unit.Properties["content_fingerprint"] != fingerprint {
					t.Errorf("%s run recorded %v", fingerprint, unit.Properties)
				}
				clear(calls)
				if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err != nil || len(calls) != 0 {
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
	ingesttest.RequireCommand(t, "mutool")
	tr := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: tr})
	t.Cleanup(func() { _ = db.Close() })
	m := &ingesttest.Models{}
	svc := &Service{cfg: &cfg, db: db, models: m}
	segments := []api.TranscriptionSegmentDTO{{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)}}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://interrupted-" + uuid.NewString() + ".invalid"},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(ingesttest.PDF([]string{"Types", "Programs"})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	key := courseindex.UnitOwner(req.Settings.ArtemisBaseUrl, req.PyrisLectureUnit)
	pages := func() []vector.Hit {
		t.Helper()
		rows, err := svc.index().AllOwned(t.Context(), vector.Lectures, key, vector.Filter{}, slides.Properties)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	run := func(failing string) error {
		m.OnChat = func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
			if request.Role.Pipeline == failing {
				return llm.ChatResult{}, errors.New("model outage")
			}
			return (&ingesttest.Models{}).Chat(ctx, request)
		}
		_, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{})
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
	if got, err := svc.Census(t.Context(), key.BaseURL, key.CourseID); err != nil || got.Units[0].ContentFingerprint != nil {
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
	assertCensus(t, svc, key.BaseURL, key.CourseID, "v2")
}

// The process can stop between two write batches. Every slide then has rows, but
// a slide with many chunks is incomplete.
func TestDockerInterruptedBatches(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	tr := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: tr})
	t.Cleanup(func() { _ = db.Close() })
	svc := &Service{cfg: &cfg, db: db, models: &ingesttest.Models{OnChat: func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
		if request.Role.Pipeline == job.SlidePipeline && request.ResponseFormat == nil && request.Role.Name != "vision_chat" {
			return llm.ChatResult{Text: strings.Repeat("Type systems ensure values have predictable behavior. ", 1200)}, nil
		}
		return (&ingesttest.Models{}).Chat(ctx, request)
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
				ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(ingesttest.PDF([]string{"Types"})),
				Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
			}
			req := api.IngestionPipelineExecutionDto{
				Settings:         api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://batches-" + uuid.NewString() + ".invalid"},
				PyrisLectureUnit: unit,
			}
			key := courseindex.UnitOwner(req.Settings.ArtemisBaseUrl, unit)
			rows := func() (rows []vector.Hit, unfinished int) {
				t.Helper()
				rows, err := svc.index().AllOwned(t.Context(), tc.collection, key, vector.Filter{}, []string{"page_number", tc.marker})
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
			if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err == nil {
				t.Fatal("the rejected batch was not noticed")
			}
			tr.class = ""
			partial, unfinished := rows()
			if len(partial) != 101 || unfinished != 1 {
				t.Fatalf("%d rows, %d marked as unfinished", len(partial), unfinished)
			}
			if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err != nil {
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
	ingesttest.RequireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	m := &ingesttest.Models{OnChat: func(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
		if strings.Contains(req.Role.Pipeline, "summary") {
			return llm.ChatResult{Text: " "}, nil
		}
		return (&ingesttest.Models{}).Chat(ctx, req)
	}}
	svc := &Service{cfg: &cfg, db: db, models: m}
	req := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://empty-" + uuid.NewString() + ".invalid"},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(ingesttest.PDF([]string{"Types"})),
		},
	}
	if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err != nil {
		t.Fatalf("an empty summary failed the unit: %v (%v)", err, errors.Unwrap(err))
	}
	m.OnChat = nil
	calls, visions := m.ChatCalls.Load(), m.VisionCalls.Load()
	if _, err := svc.Lecture(t.Context(), req, &ingesttest.Reporter{}); err != nil {
		t.Fatal(err)
	}
	if m.ChatCalls.Load() == calls || m.VisionCalls.Load() != visions {
		t.Error("the next run must repeat only the empty summaries")
	}
}
