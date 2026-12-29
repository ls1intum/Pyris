package ingest

// This file tests what happens after a failure in the middle of a job.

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

// TestDockerRetryReusesFinishedWork makes sure that a failure of a model near
// the end does not repeat the paid work for slides and transcript, and that the
// finished unit does not lose its quality record.
func TestDockerRetryReusesFinishedWork(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	models := &ingesttest.Models{}
	service := &Service{cfg: &cfg, db: db, models: models}
	baseURL := "https://retry-" + uuid.NewString() + ".invalid"
	const course = 2147483871
	segments := []api.TranscriptionSegmentDTO{{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)}}
	request := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: baseURL},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: course, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("first"), PdfFile: api.Ptr(ingesttest.NewPDF([]string{"Types", "Programs"})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	for _, step := range []struct{ name, failing string }{
		{"transcript", job.TranscriptPipeline},
		{"slide summary", "lecture_unit_segment_summary_pipeline"},
		{"unit summary", "lecture_unit_summary_pipeline"},
	} {
		t.Run(step.name, func(t *testing.T) {
			request.PyrisLectureUnit.LectureUnitId++
			for version, fingerprint := range []string{"first", "changed"} {
				request.PyrisLectureUnit.AttachmentVersion = api.Ptr(version + 1)
				request.PyrisLectureUnit.ContentFingerprint = api.Ptr(fingerprint)
				content := []string{"Types", "Programs"}[:2-version]
				request.PyrisLectureUnit.PdfFile = api.Ptr(ingesttest.NewPDF(content))
				calls := make(map[string]int)
				var mu sync.Mutex
				failing := step.failing
				models.OnChat = func(ctx context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
					mu.Lock()
					defer mu.Unlock()
					calls[modelRequest.Role.Pipeline]++
					if modelRequest.Role.Pipeline == failing {
						return llm.ChatResult{}, errors.New("model outage")
					}
					return (&ingesttest.Models{}).Chat(ctx, modelRequest)
				}
				if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err == nil {
					t.Fatal("ingestion hid a model outage")
				}
				failing = ""
				clear(calls)
				if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err != nil {
					t.Fatalf("retry: %v (%v)", err, errors.Unwrap(err))
				}
				if calls[job.SlidePipeline] != 0 || step.failing != job.TranscriptPipeline && calls[job.TranscriptPipeline] != 0 {
					t.Errorf("%s run repeated finished work: %v", fingerprint, calls)
				}
				owner := courseindex.UnitOwner(baseURL, request.PyrisLectureUnit)
				unit, err := service.readStoredUnit(t.Context(), owner)
				if err != nil {
					t.Fatal(err)
				}
				counts, known := slides.ParseChunkCounts(unit.Properties["expected_chunk_counts"])
				if !known || len(counts) != len(content) || unit.Properties["quality_score"] != 1.0 ||
					unit.Properties["ingestion_pipeline_version"] != slides.PipelineVersion || unit.Properties["content_fingerprint"] != fingerprint {
					t.Errorf("%s run recorded %v", fingerprint, unit.Properties)
				}
				clear(calls)
				if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err != nil || len(calls) != 0 {
					t.Errorf("a finished unit is not recognized: %v, %v", calls, err)
				}
			}
		})
	}
}

// TestDockerInterruptedReplacement ends jobs between two steps of the
// replacement. The next one must not take what it finds for a finished unit.
func TestDockerInterruptedReplacement(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	transport := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: transport})
	t.Cleanup(func() { _ = db.Close() })
	models := &ingesttest.Models{}
	service := &Service{cfg: &cfg, db: db, models: models}
	segments := []api.TranscriptionSegmentDTO{{StartTime: 0, EndTime: 2, Text: "This explains types.", SlideNumber: api.Ptr(1)}}
	request := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://interrupted-" + uuid.NewString() + ".invalid"},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(ingesttest.NewPDF([]string{"Types", "Programs"})),
			Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
		},
	}
	owner := courseindex.UnitOwner(request.Settings.ArtemisBaseUrl, request.PyrisLectureUnit)
	pages := func() []vector.Hit {
		t.Helper()
		rows, err := service.index().AllOwned(t.Context(), vector.Lectures, owner, vector.Filter{}, slides.Properties)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	run := func(failing string) error {
		models.OnChat = func(ctx context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
			if modelRequest.Role.Pipeline == failing {
				return llm.ChatResult{}, errors.New("model outage")
			}
			return (&ingesttest.Models{}).Chat(ctx, modelRequest)
		}
		_, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{})
		return err
	}

	// A chunk is missing, but every page has another one.
	transport.dropPage.Store(true)
	if err := run(""); err == nil {
		t.Fatal("a lost chunk was not noticed")
	}
	transport.dropPage.Store(false)
	partial := len(pages())
	if err := run(""); err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}
	if partial == 0 || len(pages()) != partial+1 {
		t.Fatalf("the retry accepted %d stored chunks as the complete deck, now %d", partial, len(pages()))
	}

	// The forced run improves the pages of a finished unit and then fails.
	const segmentPipeline = "lecture_unit_segment_summary_pipeline"
	request.PyrisLectureUnit.ForceReingest = api.Ptr(true)
	if run(segmentPipeline) == nil {
		t.Fatal("ingestion hid a model outage")
	}
	request.PyrisLectureUnit.ForceReingest = nil
	if got, err := service.LectureCensus(t.Context(), owner.BaseURL, owner.CourseID); err != nil || got.Units[0].ContentFingerprint != nil {
		t.Errorf("Artemis takes the unfinished unit for current: %+v, %v", got.Units, err)
	}
	if run(segmentPipeline) == nil {
		t.Error("the retry kept summaries of the earlier pages")
	}
	if err := run(""); err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}

	// The instructor removed the PDF. It must disappear although the run fails.
	request.PyrisLectureUnit.PdfFile, request.PyrisLectureUnit.ContentFingerprint = nil, api.Ptr("v2")
	if run(segmentPipeline) == nil {
		t.Fatal("ingestion hid a model outage")
	}
	if rows := pages(); len(rows) != 0 {
		t.Errorf("%d chunks of the removed PDF are still searchable", len(rows))
	}
	if err := run(""); err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}
	assertCensus(t, service, owner.BaseURL, owner.CourseID, "v2")
}

// TestDockerInterruptedBatches ends jobs between two batches of one write.
// Every slide has rows then, but a slide with many chunks is incomplete.
func TestDockerInterruptedBatches(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	transport := &rejectingWriteTransport{delegate: http.DefaultTransport}
	db := vector.New(cfg.Weaviate, &http.Client{Transport: transport})
	t.Cleanup(func() { _ = db.Close() })
	service := &Service{cfg: &cfg, db: db, models: &ingesttest.Models{OnChat: func(ctx context.Context, modelRequest llm.ChatRequest) (llm.ChatResult, error) {
		if modelRequest.Role.Pipeline == job.SlidePipeline && modelRequest.ResponseFormat == nil && modelRequest.Role.Name != "vision_chat" {
			return llm.ChatResult{Text: strings.Repeat("Type systems ensure values have predictable behavior. ", 1200)}, nil
		}
		return (&ingesttest.Models{}).Chat(ctx, modelRequest)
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
				ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(ingesttest.NewPDF([]string{"Types"})),
				Transcription: &api.TranscriptionDTO{Language: api.Ptr("en"), Segments: &segments},
			}
			request := api.IngestionPipelineExecutionDto{
				Settings:         api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://batches-" + uuid.NewString() + ".invalid"},
				PyrisLectureUnit: unit,
			}
			owner := courseindex.UnitOwner(request.Settings.ArtemisBaseUrl, unit)
			rows := func() (rows []vector.Hit, unfinished int) {
				t.Helper()
				rows, err := service.index().AllOwned(t.Context(), tc.collection, owner, vector.Filter{}, []string{"page_number", tc.marker})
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
			transport.class, transport.accept = tc.class, 2
			if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err == nil {
				t.Fatal("the rejected batch was not noticed")
			}
			transport.class = ""
			partial, unfinished := rows()
			if len(partial) != 101 || unfinished != 1 {
				t.Fatalf("%d rows, %d marked as unfinished", len(partial), unfinished)
			}
			if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err != nil {
				t.Fatalf("%v (%v)", err, errors.Unwrap(err))
			}
			if complete, unfinished := rows(); len(complete) <= len(partial) || unfinished != 0 {
				t.Errorf("the retry left %d rows, %d marked as unfinished", len(complete), unfinished)
			}
		})
	}
}

// TestDockerEmptySummaryKeepsTheUnit makes sure that an empty summary does not
// fail the job, and that the next job writes only the summaries again.
func TestDockerEmptySummaryKeepsTheUnit(t *testing.T) {
	cfg := dockerConfig(t)
	ingesttest.RequireCommand(t, "mutool")
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	models := &ingesttest.Models{OnChat: func(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
		if strings.Contains(request.Role.Pipeline, "summary") {
			return llm.ChatResult{Text: " "}, nil
		}
		return (&ingesttest.Models{}).Chat(ctx, request)
	}}
	service := &Service{cfg: &cfg, db: db, models: models}
	request := api.IngestionPipelineExecutionDto{
		Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://empty-" + uuid.NewString() + ".invalid"},
		PyrisLectureUnit: api.LectureUnitPageDTO{
			CourseId: 1, LectureId: 2, LectureUnitId: 3, AttachmentVersion: api.Ptr(1), CourseLanguage: api.Ptr("en"),
			ContentFingerprint: api.Ptr("v1"), PdfFile: api.Ptr(ingesttest.NewPDF([]string{"Types"})),
		},
	}
	if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err != nil {
		t.Fatalf("an empty summary failed the unit: %v (%v)", err, errors.Unwrap(err))
	}
	models.OnChat = nil
	calls, visions := models.ChatCalls.Load(), models.VisionCalls.Load()
	if _, err := service.IngestLecture(t.Context(), request, &ingesttest.Reporter{}); err != nil {
		t.Fatal(err)
	}
	if models.ChatCalls.Load() == calls || models.VisionCalls.Load() != visions {
		t.Error("the next run must repeat only the empty summaries")
	}
}
