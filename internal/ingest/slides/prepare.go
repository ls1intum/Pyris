package slides

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/language"
	"github.com/ls1intum/Pyris/internal/vector"
)

const PipelineVersion = 1

func ParseChunkCounts(raw any) (map[int]int, bool) {
	serialized, ok := raw.(string)
	if !ok {
		return nil, false
	}
	var counts map[int]int
	if err := json.Unmarshal([]byte(serialized), &counts); err != nil || counts == nil {
		return nil, false
	}
	for page, count := range counts {
		if page < 1 || count < 1 {
			return nil, false
		}
	}
	return counts, true
}

// describe adds what this run found out about the pages to the unit record.
func (p *Plan) Describe(properties map[string]any) error {
	if p.version {
		properties["ingestion_pipeline_version"] = PipelineVersion
	}
	if p.ChunkCounts != nil {
		counts, err := json.Marshal(p.ChunkCounts)
		if err != nil {
			return err
		}
		properties["expected_chunk_counts"] = string(counts)
	}
	if !p.Present {
		properties["quality_score"], properties["quality_flags"] = nil, nil
	} else if p.score != nil {
		flags, err := json.Marshal(p.flags)
		if err != nil {
			return err
		}
		properties["quality_score"], properties["quality_flags"] = *p.score, string(flags)
	}
	return nil
}

const noSlideContent = "[This slide has no extractable text and could not be described.]"

const (
	billingPages = "IRIS_LECTURE_INGESTION"
	pageFailed   = "PAGE_INGESTION_FAILED"
	visionFailed = "SLIDE_VISION_FAILED"
)

type Plan struct {
	courseindex.Replacement
	Present        bool
	Language       string
	DisplayNumbers []int
	ChunkCounts    map[int]int
	score          *float64
	flags          []string
	version        bool
}

var Properties = []string{
	"page_number", "attachment_version", "ingestion_run_id", "display_page_number", "course_language",
	"page_text_content", "hidden_until",
}

type Preparer struct {
	Config *config.Config
	Models job.Models
	Index  courseindex.Store
}

func (s *Preparer) Prepare(ctx context.Context, p *job.Progress, key courseindex.Owner, req api.IngestionPipelineExecutionDto, runID string, baseline map[string]any) (Plan, error) {
	unit := req.PyrisLectureUnit
	old, capped, err := s.Index.Owned(ctx, vector.Lectures, key, vector.Filter{}, s.Index.RowLimit(), Properties...)
	if err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not read the indexed PDF.", err)
	}
	if capped {
		return Plan{}, job.Failure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire PDF page range.", errors.New("page chunk lookup reached its row limit"))
	}
	result := Plan{Replacement: courseindex.Replacement{Stored: old}, Present: api.Value(unit.PdfFile) != ""}
	if !result.Present {
		result.Replaced = len(old) > 0
		result.ChunkCounts = map[int]int{}
		return result, nil
	}

	dir, err := os.MkdirTemp("", "pyris-pdf-")
	if err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not prepare the PDF.", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "slides.pdf")
	if err := decodePDF(path, api.Value(unit.PdfFile)); err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not decode the PDF attachment.", err)
	}
	pages, err := extractPDF(ctx, path)
	if err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not read the PDF attachment.", err)
	}
	if len(pages) == 0 {
		return Plan{}, job.Failure(ctx, "NO_INGESTIBLE_CONTENT", "The PDF attachment has no readable pages.", errors.New("empty PDF"))
	}

	result.Language = s.courseLanguage(unit, pages)
	manifest, known := ParseChunkCounts(baseline["expected_chunk_counts"])
	structurallyCurrent, display := Complete(old, len(pages), api.Value(unit.AttachmentVersion), result.Language, manifest, known)
	if baseline["expected_chunk_counts"] != nil && !known {
		structurallyCurrent = false
	}
	force := api.Value(unit.ForceReingest)
	if structurallyCurrent && !force {
		result.DisplayNumbers = display
		if baseline == nil {
			// An earlier first attempt stored these pages but failed before it
			// could record their quality in the unit.
			byPage := make(map[int][]string)
			for _, row := range old {
				page, _ := row.Properties["page_number"].(int)
				text, _ := row.Properties["page_text_content"].(string)
				byPage[page] = append(byPage[page], text)
			}
			result.assess(byPage)
		}
		return result, nil
	}

	interpreted, err := job.Parallel(ctx, len(pages), s.Config.LectureIngestion.VisionConcurrency,
		func(ctx context.Context, i int) (slide, error) {
			previous := ""
			if i > 0 {
				previous = pages[i-1]
			}
			encoded, err := renderPDFPage(ctx, path, i+1)
			if err != nil {
				return slide{}, job.Failure(ctx, pageFailed, "Could not render a PDF slide.", err)
			}
			return s.interpretSlide(ctx, p, req.Settings, encoded, pages[i], previous, api.Value(unit.LectureName), result.Language)
		},
		func(finished int) { p.Stage("vision", finished, len(pages)) },
	)
	if err != nil {
		return Plan{}, err
	}

	numbers := make([]int, len(interpreted))
	byPage := make(map[int][]string, len(interpreted))
	for i, page := range interpreted {
		numbers[i] = page.display
		byPage[i+1] = splitText(page.text, 512, 102, slideSplitters)
	}
	result.DisplayNumbers = reconcileDisplayNumbers(numbers)
	result.assess(byPage)
	if stored, ok := baseline["quality_score"].(float64); force && structurallyCurrent && ok && stored > *result.score {
		result.DisplayNumbers, result.score, result.flags, result.ChunkCounts = display, nil, nil, nil
		return result, nil
	}

	result.Replaced = true
	for i, number := range result.DisplayNumbers {
		page := i + 1
		chunks := byPage[page]
		if len(chunks) == 0 {
			return Plan{}, job.Failure(ctx, pageFailed, "Could not index text for every PDF slide.", fmt.Errorf("slide %d has no content", page))
		}
		for _, chunk := range chunks {
			properties := key.Properties()
			properties["page_number"] = page
			properties["display_page_number"] = number
			properties["attachment_version"] = api.Value(unit.AttachmentVersion)
			properties["course_language"] = result.Language
			properties["page_text_content"] = chunk
			properties["ingestion_run_id"] = runID
			result.Prepared = append(result.Prepared, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
	}
	if err := job.EmbedObjects(ctx, s.Models, p, "embedding", job.Role(req.Settings, job.SlidePipeline, "embedding"), result.Prepared, "page_text_content"); err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not embed the PDF slides.", err)
	}
	return result, nil
}

// assess records what the unit has to know about its pages.
func (p *Plan) assess(byPage map[int][]string) {
	score, flags := assessPages(byPage)
	p.version, p.score, p.flags = true, &score, flags
	p.ChunkCounts = make(map[int]int, len(byPage))
	for page, chunks := range byPage {
		p.ChunkCounts[page] = len(chunks)
	}
}

func Complete(rows []vector.Hit, total, version int, expectedLanguage string, manifest map[int]int, known bool) (bool, []int) {
	if len(rows) == 0 || total == 0 {
		return false, nil
	}
	counts := make(map[int]int)
	display := make([]int, total)
	generation := rows[0].Properties["ingestion_run_id"]
	code := language.Code(expectedLanguage)
	for _, row := range rows {
		p := row.Properties
		page, _ := p["page_number"].(int)
		storedLanguage, _ := p["course_language"].(string)
		number, hasNumber := p["display_page_number"].(int)
		if page < 1 || page > total || p["attachment_version"] != version || code == "" ||
			language.Code(storedLanguage) != code || p["ingestion_run_id"] != generation || !hasNumber {
			return false, nil
		}
		if counts[page] > 0 && display[page-1] != number {
			return false, nil
		}
		counts[page]++
		display[page-1] = number
	}
	return len(counts) == total && (!known || maps.Equal(counts, manifest)), display
}

func (s *Preparer) courseLanguage(unit api.LectureUnitPageDTO, pages []string) string {
	if declared := strings.TrimSpace(api.Value(unit.CourseLanguage)); declared != "" {
		return declared
	}
	cfg := s.Config.LectureIngestion
	sample := []rune(strings.TrimSpace(strings.Join(pages, "\n")))
	if len(sample) >= cfg.LanguageDetectionMinChars && cfg.LanguageDetectionMaxChars > 0 {
		if detected := language.Detect(string(sample[:min(len(sample), cfg.LanguageDetectionMaxChars)])); detected != "" {
			return detected
		}
	}
	return cfg.DefaultLanguage
}
