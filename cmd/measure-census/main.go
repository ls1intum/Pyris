// Command measure-census times a course census against a disposable local Weaviate.
// No configured provider is invoked. Rows are scoped to a dedicated test installation.
package main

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

const course = 987654321
const base = "http://census-measurement.invalid"
const target = 30

type options struct {
	units, pages, chunks, videos, rows, parallel, repeats, samples, dimension int
	keep                                                                      bool
	output                                                                    string
}

func main() {
	var o options
	flag.IntVar(&o.units, "pdf-units", 50, "number of PDF units")
	flag.IntVar(&o.pages, "pages", 100, "pages per PDF")
	flag.IntVar(&o.chunks, "chunks-per-page", 2, "chunks per page")
	flag.IntVar(&o.videos, "video-units", 5, "number of transcript-only units")
	flag.IntVar(&o.rows, "transcript-rows", 300, "total transcript rows")
	flag.IntVar(&o.parallel, "parallel", 16, "concurrent object checks")
	flag.IntVar(&o.repeats, "repeats", 3, "measurements per mode")
	flag.IntVar(&o.samples, "latency-samples", 200, "individual latency samples")
	flag.IntVar(&o.dimension, "vector-dim", 8, "synthetic vector dimension")
	flag.BoolVar(&o.keep, "keep", false, "leave synthetic rows for inspection")
	flag.StringVar(&o.output, "output", "", "write results as JSON")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(o options) error {
	if min(o.units, o.pages, o.chunks, o.videos, o.parallel, o.repeats, o.samples, o.dimension) < 1 || o.rows < o.videos {
		return errors.New("sizes and parallelism must be positive, with at least one row per video")
	}
	cfg, err := config.Application()
	if err != nil {
		return err
	}
	switch cfg.Weaviate.Host {
	case "127.0.0.1", "localhost", "::1":
	default:
		return errors.New("only a disposable local Weaviate may be seeded")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = o.parallel
	defer transport.CloseIdleConnections()
	ctx := context.Background()
	db := vector.New(cfg.Weaviate, &http.Client{Transport: transport})
	defer db.Close()
	if err := db.Ensure(ctx); err != nil {
		return err
	}
	cleanup := func() error {
		for _, class := range []string{vector.Lectures, vector.LectureUnits, vector.LectureUnitSegments, vector.LectureTranscriptions} {
			if !db.InstanceExact(class) {
				return errors.New("measurement requires completed exact base URL migration")
			}
			if _, err := db.Delete(ctx, class, vector.And(vector.Equal("course_id", course), db.InstanceFilter(class, base))); err != nil {
				return err
			}
		}
		return nil
	}
	if err := cleanup(); err != nil {
		return err
	}
	if !o.keep {
		defer func() {
			if err := cleanup(); err != nil {
				fmt.Fprintln(os.Stderr, "cleanup failed:", err)
			}
		}()
	}
	start := time.Now()
	rows := o.fixture()
	for class, objects := range rows {
		if err := db.Write(ctx, class, objects); err != nil {
			return err
		}
	}
	seeded := time.Since(start)
	samples := rows[vector.Lectures][:min(o.samples, len(rows[vector.Lectures]))]
	start = time.Now()
	for _, row := range samples {
		if found, err := db.Exists(ctx, vector.Lectures, row.ID); err != nil || !found {
			return fmt.Errorf("cannot read seeded chunk %s", row.ID)
		}
	}
	latency := time.Since(start).Seconds() * 1000 / float64(len(samples))
	measure := func(n int) ([]float64, api.IngestionCensusDTO, error) {
		cfg.LectureIngestion.CensusConfirmConcurrency = n
		svc := ingest.New(cfg, db, nil)
		times := make([]float64, o.repeats)
		var result api.IngestionCensusDTO
		for i := range times {
			start := time.Now()
			result, err = svc.Census(ctx, base, course)
			if err != nil {
				return nil, result, err
			}
			times[i] = time.Since(start).Seconds()
		}
		return times, result, nil
	}
	single, a, err := measure(1)
	if err != nil {
		return err
	}
	parallel, b, err := measure(o.parallel)
	if err != nil {
		return err
	}
	same := reflect.DeepEqual(a, b)
	var mean float64
	for _, t := range parallel {
		mean += t / float64(len(parallel))
	}
	countOK := len(a.Units) == o.units+o.videos && !a.Truncated
	for i, unit := range a.Units {
		if i < o.units {
			countOK = countOK && unit.ChunkCount == o.pages*o.chunks && unit.SegmentCount == o.pages
		} else {
			countOK = countOK && unit.TranscriptionCount > 0
		}
	}
	passed := mean < target && same && countOK
	report := map[string]any{
		"environment":  map[string]string{"weaviate_host": cfg.Weaviate.URL(), "go": runtime.Version(), "machine": runtime.GOOS + "/" + runtime.GOARCH},
		"data_size":    map[string]int{"unit_rows": len(rows[vector.LectureUnits]), "page_chunks": len(rows[vector.Lectures]), "segments": len(rows[vector.LectureUnitSegments]), "transcript_rows": len(rows[vector.LectureTranscriptions])},
		"seed_seconds": seeded.Seconds(), "mean_read_latency_ms": latency, "sequential_seconds": single, "parallel_concurrency": o.parallel,
		"parallel_seconds": parallel, "same_result": same, "complete": countOK,
		"acceptance": map[string]any{"limit_seconds": target, "parallel_mean_seconds": mean, "passed": passed},
	}
	out, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if o.output != "" {
		if err := os.WriteFile(o.output, append(out, '\n'), 0644); err != nil {
			return err
		}
	}
	if !passed {
		return errors.New("census timing or correctness check failed")
	}
	return nil
}

func (o options) fixture() map[string][]vector.Object {
	rng := rand.New(rand.NewPCG(0, 0))
	rows := map[string][]vector.Object{}
	add := func(class string, id int, extra map[string]any) {
		v := make([]float32, o.dimension)
		for i := range v {
			v[i] = rng.Float32()
		}
		data := map[string]any{"base_url": base, "base_url_exact": base, "course_id": course, "lecture_id": 1, "lecture_unit_id": id}
		maps.Copy(data, extra)
		rows[class] = append(rows[class], vector.Object{ID: uuid.NewString(), Properties: data, Vector: v})
	}
	counts := map[int]int{}
	for page := 1; page <= o.pages; page++ {
		counts[page] = o.chunks
	}
	raw, _ := json.Marshal(counts)
	for i := range o.units {
		id := i + 1000
		add(vector.LectureUnits, id, map[string]any{"course_language": "en", "expected_chunk_counts": string(raw), "content_fingerprint": "v1:measure-" + strconv.Itoa(id)})
		for page := 1; page <= o.pages; page++ {
			for j := range o.chunks {
				add(vector.Lectures, id, map[string]any{"page_number": page, "display_page_number": page, "attachment_version": 1,
					"ingestion_run_id": "measure-run-" + strconv.Itoa(id), "page_text_content": fmt.Sprintf("synthetic page %d chunk %d", page, j)})
			}
			add(vector.LectureUnitSegments, id, map[string]any{"page_number": page, "display_page_number": page, "segment_summary": fmt.Sprintf("synthetic summary of page %d", page)})
		}
	}
	for i := range o.rows {
		id := max(5000, 1000+o.units) + i%o.videos
		segment := i / o.videos
		add(vector.LectureTranscriptions, id, map[string]any{"page_number": 1, "ingestion_run_id": "measure-run-" + strconv.Itoa(id),
			"segment_start_time": segment * 10, "segment_end_time": (segment + 1) * 10, "segment_text": fmt.Sprintf("synthetic transcript segment %d", segment)})
	}
	return rows
}
