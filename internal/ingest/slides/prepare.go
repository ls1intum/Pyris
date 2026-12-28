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
func (p *Plan) SetUnitProperties(properties map[string]any) error {
	if p.assessed {
		properties["ingestion_pipeline_version"] = PipelineVersion
	}
	if p.ChunkCounts != nil {
		chunkCounts, err := json.Marshal(p.ChunkCounts)
		if err != nil {
			return err
		}
		properties["expected_chunk_counts"] = string(chunkCounts)
	}
	if !p.HasPDF {
		properties["quality_score"], properties["quality_flags"] = nil, nil
	} else if p.qualityScore != nil {
		flags, err := json.Marshal(p.qualityFlags)
		if err != nil {
			return err
		}
		properties["quality_score"], properties["quality_flags"] = *p.qualityScore, string(flags)
	}
	return nil
}

const noContentText = "[This slide has no extractable text and could not be described.]"

const (
	slideBilling = "IRIS_LECTURE_INGESTION"
	pageFailed   = "PAGE_INGESTION_FAILED"
	visionFailed = "SLIDE_VISION_FAILED"
)

type Plan struct {
	courseindex.Replacement
	HasPDF         bool
	Language       string
	DisplayNumbers []int
	ChunkCounts    map[int]int
	qualityScore   *float64
	qualityFlags   []string
	assessed       bool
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

func (p *Preparer) Prepare(ctx context.Context, progress *job.Progress, owner courseindex.Owner, request api.IngestionPipelineExecutionDto, runID string, storedUnit map[string]any) (Plan, error) {
	unit := request.PyrisLectureUnit
	storedRows, capped, err := p.Index.Owned(ctx, vector.Lectures, owner, vector.Filter{}, p.Index.RowLimit(), Properties...)
	if err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not read the indexed PDF.", err)
	}
	if capped {
		return Plan{}, job.Failure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire PDF page range.", errors.New("page chunk lookup reached its row limit"))
	}
	plan := Plan{Replacement: courseindex.Replacement{Stored: storedRows}, HasPDF: api.Value(unit.PdfFile) != ""}
	if !plan.HasPDF {
		plan.Replaced = len(storedRows) > 0
		plan.ChunkCounts = map[int]int{}
		return plan, nil
	}

	tempDir, err := os.MkdirTemp("", "pyris-pdf-")
	if err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not prepare the PDF.", err)
	}
	defer os.RemoveAll(tempDir)
	path := filepath.Join(tempDir, "slides.pdf")
	if err := decodePDF(path, api.Value(unit.PdfFile)); err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not decode the PDF attachment.", err)
	}
	pageTexts, err := extractPageTexts(ctx, path)
	if err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not read the PDF attachment.", err)
	}
	if len(pageTexts) == 0 {
		return Plan{}, job.Failure(ctx, "NO_INGESTIBLE_CONTENT", "The PDF attachment has no readable pages.", errors.New("empty PDF"))
	}

	plan.Language = p.detectCourseLanguage(unit, pageTexts)
	expectedCounts, countsKnown := ParseChunkCounts(storedUnit["expected_chunk_counts"])
	isCurrent, storedNumbers := IsComplete(storedRows, len(pageTexts), api.Value(unit.AttachmentVersion), plan.Language, expectedCounts, countsKnown)
	if storedUnit["expected_chunk_counts"] != nil && !countsKnown {
		isCurrent = false
	}
	force := api.Value(unit.ForceReingest)
	if isCurrent && !force {
		plan.DisplayNumbers = storedNumbers
		if storedUnit == nil {
			// An earlier first attempt stored these pages but failed before it
			// could record their quality in the unit.
			chunksByPage := make(map[int][]string)
			for _, row := range storedRows {
				page, _ := row.Properties["page_number"].(int)
				text, _ := row.Properties["page_text_content"].(string)
				chunksByPage[page] = append(chunksByPage[page], text)
			}
			plan.assess(chunksByPage)
		}
		return plan, nil
	}

	interpreted, err := job.Parallel(ctx, len(pageTexts), p.Config.LectureIngestion.VisionConcurrency,
		func(ctx context.Context, i int) (slide, error) {
			previous := ""
			if i > 0 {
				previous = pageTexts[i-1]
			}
			image, err := renderPage(ctx, path, i+1)
			if err != nil {
				return slide{}, job.Failure(ctx, pageFailed, "Could not render a PDF slide.", err)
			}
			return p.interpretSlide(ctx, progress, request.Settings, image, pageTexts[i], previous, api.Value(unit.LectureName), plan.Language)
		},
		func(finished int) { progress.ReportStageProgress("vision", finished, len(pageTexts)) },
	)
	if err != nil {
		return Plan{}, err
	}

	recognizedNumbers := make([]int, len(interpreted))
	chunksByPage := make(map[int][]string, len(interpreted))
	for i, page := range interpreted {
		recognizedNumbers[i] = page.displayNumber
		chunksByPage[i+1] = splitText(page.text, 512, 102, slideSeparators)
	}
	plan.DisplayNumbers = reconcileDisplayNumbers(recognizedNumbers)
	plan.assess(chunksByPage)
	if storedScore, ok := storedUnit["quality_score"].(float64); force && isCurrent && ok && storedScore > *plan.qualityScore {
		plan.DisplayNumbers, plan.qualityScore, plan.qualityFlags, plan.ChunkCounts = storedNumbers, nil, nil, nil
		return plan, nil
	}

	plan.Replaced = true
	for i, number := range plan.DisplayNumbers {
		page := i + 1
		chunks := chunksByPage[page]
		if len(chunks) == 0 {
			return Plan{}, job.Failure(ctx, pageFailed, "Could not index text for every PDF slide.", fmt.Errorf("slide %d has no content", page))
		}
		for _, chunk := range chunks {
			properties := owner.Properties()
			properties["page_number"] = page
			properties["display_page_number"] = number
			properties["attachment_version"] = api.Value(unit.AttachmentVersion)
			properties["course_language"] = plan.Language
			properties["page_text_content"] = chunk
			properties["ingestion_run_id"] = runID
			plan.Prepared = append(plan.Prepared, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
	}
	if err := job.EmbedObjects(ctx, p.Models, progress, "embedding", job.ModelRole(request.Settings, job.SlidePipeline, "embedding"), plan.Prepared, "page_text_content"); err != nil {
		return Plan{}, job.Failure(ctx, pageFailed, "Could not embed the PDF slides.", err)
	}
	return plan, nil
}

// assess records what the unit has to know about its pages.
func (p *Plan) assess(chunksByPage map[int][]string) {
	score, flags := assessPages(chunksByPage)
	p.assessed, p.qualityScore, p.qualityFlags = true, &score, flags
	p.ChunkCounts = make(map[int]int, len(chunksByPage))
	for page, chunks := range chunksByPage {
		p.ChunkCounts[page] = len(chunks)
	}
}

func IsComplete(rows []vector.Hit, pageCount, attachmentVersion int, expectedLanguage string, expectedCounts map[int]int, countsKnown bool) (bool, []int) {
	if len(rows) == 0 || pageCount == 0 {
		return false, nil
	}
	chunkCounts := make(map[int]int)
	displayNumbers := make([]int, pageCount)
	runID := rows[0].Properties["ingestion_run_id"]
	languageCode := language.ParseCode(expectedLanguage)
	for _, row := range rows {
		rowProperties := row.Properties
		page, _ := rowProperties["page_number"].(int)
		storedLanguage, _ := rowProperties["course_language"].(string)
		number, hasNumber := rowProperties["display_page_number"].(int)
		if page < 1 || page > pageCount || rowProperties["attachment_version"] != attachmentVersion || languageCode == "" ||
			language.ParseCode(storedLanguage) != languageCode || rowProperties["ingestion_run_id"] != runID || !hasNumber {
			return false, nil
		}
		if chunkCounts[page] > 0 && displayNumbers[page-1] != number {
			return false, nil
		}
		chunkCounts[page]++
		displayNumbers[page-1] = number
	}
	return len(chunkCounts) == pageCount && (!countsKnown || maps.Equal(chunkCounts, expectedCounts)), displayNumbers
}

func (p *Preparer) detectCourseLanguage(unit api.LectureUnitPageDTO, pageTexts []string) string {
	if declared := strings.TrimSpace(api.Value(unit.CourseLanguage)); declared != "" {
		return declared
	}
	settings := p.Config.LectureIngestion
	sample := []rune(strings.TrimSpace(strings.Join(pageTexts, "\n")))
	if len(sample) >= settings.LanguageDetectionMinChars && settings.LanguageDetectionMaxChars > 0 {
		if detected := language.Detect(string(sample[:min(len(sample), settings.LanguageDetectionMaxChars)])); detected != "" {
			return detected
		}
	}
	return settings.DefaultLanguage
}
