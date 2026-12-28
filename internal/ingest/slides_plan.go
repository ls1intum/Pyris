package ingest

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
	"github.com/ls1intum/Pyris/internal/language"
	"github.com/ls1intum/Pyris/internal/vector"
)

const PipelineVersion = 1

func parseChunkCounts(raw any) (map[int]int, bool) {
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
func (p *pdfPlan) describe(properties map[string]any) error {
	if p.version {
		properties["ingestion_pipeline_version"] = PipelineVersion
	}
	if p.counts != nil {
		counts, err := json.Marshal(p.counts)
		if err != nil {
			return err
		}
		properties["expected_chunk_counts"] = string(counts)
	}
	if !p.present {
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
	pdfPipeline  = "lecture_unit_page_ingestion_pipeline"
	billingPages = "IRIS_LECTURE_INGESTION"
	pageFailed   = "PAGE_INGESTION_FAILED"
	visionFailed = "SLIDE_VISION_FAILED"
)

type pdfPlan struct {
	sourcePlan
	present  bool
	language string
	display  []int
	counts   map[int]int
	score    *float64
	flags    []string
	version  bool
}

var chunkProperties = []string{
	"page_number", "attachment_version", "ingestion_run_id", "display_page_number", "course_language",
	"page_text_content", "hidden_until",
}

func (s *Service) preparePDF(ctx context.Context, p *runProgress, key identity, req api.IngestionPipelineExecutionDto, runID string, baseline map[string]any) (pdfPlan, error) {
	unit := req.PyrisLectureUnit
	old, capped, err := s.ownedRows(ctx, vector.Lectures, key, vector.Filter{}, s.scanLimit(), chunkProperties...)
	if err != nil {
		return pdfPlan{}, stableFailure(ctx, pageFailed, "Could not read the indexed PDF.", err)
	}
	if capped {
		return pdfPlan{}, stableFailure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire PDF page range.", errors.New("page chunk lookup reached its row limit"))
	}
	result := pdfPlan{sourcePlan: sourcePlan{old: old}, present: api.Value(unit.PdfFile) != ""}
	if !result.present {
		result.replaced = len(old) > 0
		result.counts = map[int]int{}
		return result, nil
	}

	dir, err := os.MkdirTemp("", "pyris-pdf-")
	if err != nil {
		return pdfPlan{}, stableFailure(ctx, pageFailed, "Could not prepare the PDF.", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "slides.pdf")
	if err := decodePDF(path, api.Value(unit.PdfFile)); err != nil {
		return pdfPlan{}, stableFailure(ctx, pageFailed, "Could not decode the PDF attachment.", err)
	}
	pages, err := extractPDF(ctx, path)
	if err != nil {
		return pdfPlan{}, stableFailure(ctx, pageFailed, "Could not read the PDF attachment.", err)
	}
	if len(pages) == 0 {
		return pdfPlan{}, stableFailure(ctx, "NO_INGESTIBLE_CONTENT", "The PDF attachment has no readable pages.", errors.New("empty PDF"))
	}

	result.language = s.courseLanguage(unit, pages)
	manifest, known := parseChunkCounts(baseline["expected_chunk_counts"])
	structurallyCurrent, display := completePages(old, len(pages), api.Value(unit.AttachmentVersion), result.language, manifest, known)
	if baseline["expected_chunk_counts"] != nil && !known {
		structurallyCurrent = false
	}
	force := api.Value(unit.ForceReingest)
	if structurallyCurrent && !force {
		result.display = display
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

	interpreted, err := parallel(ctx, len(pages), s.cfg.LectureIngestion.VisionConcurrency,
		func(ctx context.Context, i int) (slide, error) {
			previous := ""
			if i > 0 {
				previous = pages[i-1]
			}
			encoded, err := renderPDFPage(ctx, path, i+1)
			if err != nil {
				return slide{}, stableFailure(ctx, pageFailed, "Could not render a PDF slide.", err)
			}
			return s.interpretSlide(ctx, p, req.Settings, encoded, pages[i], previous, api.Value(unit.LectureName), result.language)
		},
		func(finished int) { p.stage("vision", finished, len(pages)) },
	)
	if err != nil {
		return pdfPlan{}, err
	}

	numbers := make([]int, len(interpreted))
	byPage := make(map[int][]string, len(interpreted))
	for i, page := range interpreted {
		numbers[i] = page.display
		byPage[i+1] = splitText(page.text, 512, 102, slideSplitters)
	}
	result.display = reconcileDisplayNumbers(numbers)
	result.assess(byPage)
	if stored, ok := baseline["quality_score"].(float64); force && structurallyCurrent && ok && stored > *result.score {
		result.display, result.score, result.flags, result.counts = display, nil, nil, nil
		return result, nil
	}

	result.replaced = true
	for i, number := range result.display {
		page := i + 1
		chunks := byPage[page]
		if len(chunks) == 0 {
			return pdfPlan{}, stableFailure(ctx, pageFailed, "Could not index text for every PDF slide.", fmt.Errorf("slide %d has no content", page))
		}
		for _, chunk := range chunks {
			properties := key.ownedProperties()
			properties["page_number"] = page
			properties["display_page_number"] = number
			properties["attachment_version"] = api.Value(unit.AttachmentVersion)
			properties["course_language"] = result.language
			properties["page_text_content"] = chunk
			properties["ingestion_run_id"] = runID
			result.objects = append(result.objects, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
	}
	if err := s.embedObjects(ctx, p, "embedding", role(req.Settings, pdfPipeline, "embedding"), result.objects, "page_text_content"); err != nil {
		return pdfPlan{}, stableFailure(ctx, pageFailed, "Could not embed the PDF slides.", err)
	}
	return result, nil
}

// assess records what the unit has to know about its pages.
func (p *pdfPlan) assess(byPage map[int][]string) {
	score, flags := assessPages(byPage)
	p.version, p.score, p.flags = true, &score, flags
	p.counts = make(map[int]int, len(byPage))
	for page, chunks := range byPage {
		p.counts[page] = len(chunks)
	}
}

func completePages(rows []vector.Hit, total, version int, expectedLanguage string, manifest map[int]int, known bool) (bool, []int) {
	if len(rows) == 0 || total == 0 {
		return false, nil
	}
	counts := make(map[int]int)
	display := make([]int, total)
	generation := rows[0].Properties["ingestion_run_id"]
	code := normalizedLanguage(expectedLanguage)
	for _, row := range rows {
		p := row.Properties
		page, _ := p["page_number"].(int)
		storedLanguage, _ := p["course_language"].(string)
		number, hasNumber := p["display_page_number"].(int)
		if page < 1 || page > total || p["attachment_version"] != version || code == "" ||
			normalizedLanguage(storedLanguage) != code || p["ingestion_run_id"] != generation || !hasNumber {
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

func (s *Service) courseLanguage(unit api.LectureUnitPageDTO, pages []string) string {
	if declared := strings.TrimSpace(api.Value(unit.CourseLanguage)); declared != "" {
		return declared
	}
	cfg := s.cfg.LectureIngestion
	sample := []rune(strings.TrimSpace(strings.Join(pages, "\n")))
	if len(sample) >= cfg.LanguageDetectionMinChars && cfg.LanguageDetectionMaxChars > 0 {
		if detected := language.Detect(string(sample[:min(len(sample), cfg.LanguageDetectionMaxChars)])); detected != "" {
			return detected
		}
	}
	return cfg.DefaultLanguage
}
