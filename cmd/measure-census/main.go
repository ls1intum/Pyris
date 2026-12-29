package main

// This file contains the whole command.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest"
	"github.com/ls1intum/Pyris/internal/vector"
)

// courseID is the artificial course. The number is far away from the courses in
// a test database.
const courseID = 987654321

// baseURL is the artificial installation. The domain "invalid" can never exist.
const baseURL = "http://census-measurement.invalid"

// limitSeconds is the longest average time for which the measurement passes.
const limitSeconds = 30

// options are the values of the flags.
type options struct {
	// pdfUnits is the number of lecture units with slides.
	pdfUnits      int
	pagesPerUnit  int
	chunksPerPage int
	// videoUnits is the number of lecture units with only a video.
	videoUnits int
	// transcriptRows is the total for all videos.
	transcriptRows int
	// concurrency is the number of rows that the parallel census checks at the
	// same time.
	concurrency int
	// repeats is the number of measurements for each of the two ways.
	repeats int
	// latencySamples is the number of single rows that are read to measure the
	// database itself.
	latencySamples  int
	vectorDimension int
	// keepRows leaves the rows in the database.
	keepRows   bool
	outputFile string
}

// main reads the flags and reports an error.
func main() {
	var settings options
	flag.IntVar(&settings.pdfUnits, "pdf-units", 50, "number of PDF units")
	flag.IntVar(&settings.pagesPerUnit, "pages", 100, "pages per PDF")
	flag.IntVar(&settings.chunksPerPage, "chunks-per-page", 2, "chunks per page")
	flag.IntVar(&settings.videoUnits, "video-units", 5, "number of transcript-only units")
	flag.IntVar(&settings.transcriptRows, "transcript-rows", 300, "total transcript rows")
	flag.IntVar(&settings.concurrency, "parallel", 16, "concurrent object checks")
	flag.IntVar(&settings.repeats, "repeats", 3, "measurements per mode")
	flag.IntVar(&settings.latencySamples, "latency-samples", 200, "individual latency samples")
	flag.IntVar(&settings.vectorDimension, "vector-dim", 8, "synthetic vector dimension")
	flag.BoolVar(&settings.keepRows, "keep", false, "leave synthetic rows for inspection")
	flag.StringVar(&settings.outputFile, "output", "", "write results as JSON")
	flag.Parse()
	if err := run(settings); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run writes the rows, measures and prints the report. It returns an error if
// the measurement does not pass.
func run(settings options) error {
	if min(settings.pdfUnits, settings.pagesPerUnit, settings.chunksPerPage, settings.videoUnits, settings.concurrency, settings.repeats, settings.latencySamples, settings.vectorDimension) < 1 || settings.transcriptRows < settings.videoUnits {
		return errors.New("sizes and parallelism must be positive, with at least one row per video")
	}
	cfg, err := config.LoadSettings()
	if err != nil {
		return err
	}
	// The command writes and deletes, so it must never reach a shared database.
	switch cfg.Weaviate.Host {
	case "127.0.0.1", "localhost", "::1":
	default:
		return errors.New("only a disposable local Weaviate may be seeded")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = settings.concurrency
	defer transport.CloseIdleConnections()
	ctx := context.Background()
	db := vector.New(cfg.Weaviate, &http.Client{Transport: transport})
	defer db.Close()
	if err := db.EnsureSchema(ctx); err != nil {
		return err
	}
	cleanup := func() error {
		for _, collection := range []string{vector.Lectures, vector.LectureUnits, vector.LectureUnitSegments, vector.LectureTranscriptions} {
			if !db.HasExactBaseURLs(collection) {
				return errors.New("measurement requires completed exact base URL migration")
			}
			if _, err := db.Delete(ctx, collection, vector.And(vector.Equal("course_id", courseID), db.InstanceFilter(collection, baseURL))); err != nil {
				return err
			}
		}
		return nil
	}
	if err := cleanup(); err != nil {
		return err
	}
	if !settings.keepRows {
		defer func() {
			if err := cleanup(); err != nil {
				fmt.Fprintln(os.Stderr, "cleanup failed:", err)
			}
		}()
	}
	start := time.Now()
	rows := settings.syntheticRows()
	for collection, objects := range rows {
		if err := db.Write(ctx, collection, objects); err != nil {
			return err
		}
	}
	seeded := time.Since(start)
	samples := rows[vector.Lectures][:min(settings.latencySamples, len(rows[vector.Lectures]))]
	start = time.Now()
	for _, row := range samples {
		if found, err := db.Exists(ctx, vector.Lectures, row.ID); err != nil || !found {
			return fmt.Errorf("cannot read seeded chunk %s", row.ID)
		}
	}
	latency := time.Since(start).Seconds() * 1000 / float64(len(samples))
	// The function runs the census several times and returns the times and the
	// last result.
	measure := func(concurrency int) ([]float64, api.IngestionCensusDTO, error) {
		cfg.LectureIngestion.CensusConfirmConcurrency = concurrency
		service := ingest.New(cfg, db, nil)
		times := make([]float64, settings.repeats)
		var result api.IngestionCensusDTO
		for i := range times {
			start := time.Now()
			result, err = service.LectureCensus(ctx, baseURL, courseID)
			if err != nil {
				return nil, result, err
			}
			times[i] = time.Since(start).Seconds()
		}
		return times, result, nil
	}
	sequentialTimes, sequentialResult, err := measure(1)
	if err != nil {
		return err
	}
	parallelTimes, parallelResult, err := measure(settings.concurrency)
	if err != nil {
		return err
	}
	sameResult := reflect.DeepEqual(sequentialResult, parallelResult)
	var mean float64
	for _, seconds := range parallelTimes {
		mean += seconds / float64(len(parallelTimes))
	}
	complete := len(sequentialResult.Units) == settings.pdfUnits+settings.videoUnits && !sequentialResult.Truncated
	for i, unit := range sequentialResult.Units {
		if i < settings.pdfUnits {
			complete = complete && unit.ChunkCount == settings.pagesPerUnit*settings.chunksPerPage && unit.SegmentCount == settings.pagesPerUnit
		} else {
			complete = complete && unit.TranscriptionCount > 0
		}
	}
	passed := mean < limitSeconds && sameResult && complete
	report := map[string]any{
		"environment":  map[string]string{"weaviate_host": cfg.Weaviate.URL(), "go": runtime.Version(), "machine": runtime.GOOS + "/" + runtime.GOARCH},
		"data_size":    map[string]int{"unit_rows": len(rows[vector.LectureUnits]), "page_chunks": len(rows[vector.Lectures]), "segments": len(rows[vector.LectureUnitSegments]), "transcript_rows": len(rows[vector.LectureTranscriptions])},
		"seed_seconds": seeded.Seconds(), "mean_read_latency_ms": latency, "sequential_seconds": sequentialTimes, "parallel_concurrency": settings.concurrency,
		"parallel_seconds": parallelTimes, "same_result": sameResult, "complete": complete,
		"acceptance": map[string]any{"limit_seconds": limitSeconds, "parallel_mean_seconds": mean, "passed": passed},
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	if settings.outputFile != "" {
		if err := os.WriteFile(settings.outputFile, append(encoded, '\n'), 0644); err != nil {
			return err
		}
	}
	if !passed {
		return errors.New("census timing or correctness check failed")
	}
	return nil
}

// syntheticRows returns the rows of the course for each collection. The
// contents are the same in every run, but the IDs are not.
func (o options) syntheticRows() map[string][]vector.Object {
	random := rand.New(rand.NewPCG(0, 0))
	rows := map[string][]vector.Object{}
	add := func(collection string, unitID int, extra map[string]any) {
		values := make([]float32, o.vectorDimension)
		for i := range values {
			values[i] = random.Float32()
		}
		properties := map[string]any{"base_url": baseURL, "base_url_exact": baseURL, "course_id": courseID, "lecture_id": 1, "lecture_unit_id": unitID}
		maps.Copy(properties, extra)
		rows[collection] = append(rows[collection], vector.Object{ID: uuid.NewString(), Properties: properties, Vector: values})
	}
	counts := map[int]int{}
	for page := 1; page <= o.pagesPerUnit; page++ {
		counts[page] = o.chunksPerPage
	}
	encodedCounts, _ := json.Marshal(counts)
	for i := range o.pdfUnits {
		unitID := i + 1000
		add(vector.LectureUnits, unitID, map[string]any{"course_language": "en", "expected_chunk_counts": string(encodedCounts), "content_fingerprint": "v1:measure-" + strconv.Itoa(unitID)})
		for page := 1; page <= o.pagesPerUnit; page++ {
			for chunk := range o.chunksPerPage {
				add(vector.Lectures, unitID, map[string]any{"page_number": page, "display_page_number": page, "attachment_version": 1,
					"ingestion_run_id": "measure-run-" + strconv.Itoa(unitID), "page_text_content": fmt.Sprintf("synthetic page %d chunk %d", page, chunk)})
			}
			add(vector.LectureUnitSegments, unitID, map[string]any{"page_number": page, "display_page_number": page, "segment_summary": fmt.Sprintf("synthetic summary of page %d", page)})
		}
	}
	for i := range o.transcriptRows {
		unitID := max(5000, 1000+o.pdfUnits) + i%o.videoUnits
		segment := i / o.videoUnits
		add(vector.LectureTranscriptions, unitID, map[string]any{"page_number": 1, "ingestion_run_id": "measure-run-" + strconv.Itoa(unitID),
			"segment_start_time": segment * 10, "segment_end_time": (segment + 1) * 10, "segment_text": fmt.Sprintf("synthetic transcript segment %d", segment)})
	}
	return rows
}
