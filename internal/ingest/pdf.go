package ingest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/language"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const noSlideContent = "[This slide has no extractable text and could not be described.]"

const (
	pdfPipeline  = "lecture_unit_page_ingestion_pipeline"
	billingPages = "IRIS_LECTURE_INGESTION"
	pageFailed   = "PAGE_INGESTION_FAILED"
	visionFailed = "SLIDE_VISION_FAILED"
)

type sourcePlan struct {
	old      []vector.Hit
	objects  []vector.Object
	replaced bool
	stored   bool // already in the index, see storeSource
}

func (p sourcePlan) inputs() []vector.Hit {
	if !p.replaced {
		return p.old
	}
	rows := make([]vector.Hit, len(p.objects))
	for i, object := range p.objects {
		rows[i] = vector.Hit{ID: object.ID, Properties: object.Properties}
	}
	return rows
}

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

func decodePDF(path, data string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	return errors.Join(err, file.Close())
}

func extractPDF(ctx context.Context, path string) ([]string, error) {
	// The structured formats split a line at every font change, which breaks
	// words with a ligature. Plain text keeps the line. It ends a page with a
	// form feed on its own line and separates blocks with an empty line.
	output, err := drawPDF(ctx, "-F", "txt", "-o", "-", path)
	if err != nil {
		if output == nil {
			return nil, err
		}
		slog.WarnContext(ctx, "PDF has defects, using its readable content", "error", err)
	}
	var texts []string
	var page strings.Builder
	for line := range strings.Lines(string(output)) {
		switch line {
		case "\f\n":
			texts = append(texts, page.String())
			page.Reset()
		case "\n":
		default:
			page.WriteString(line)
		}
	}
	return texts, nil
}

// drawPDF returns the output together with the error if MuPDF skipped a broken
// part, such as a missing resource, but still drew every page. Common PDF
// viewers show such files without a warning.
func drawPDF(ctx context.Context, args ...string) ([]byte, error) {
	output, err := commandOutput(ctx, "mutool", append([]string{"draw", "-q"}, args...)...)
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1 || len(output) == 0 || strings.Contains(err.Error(), "cannot draw")) {
		return nil, err
	}
	return output, err
}

func renderPDFPage(ctx context.Context, path string, page int) (string, error) {
	// Slides fit into the size limit at 360 dpi. A poster would need gigabytes.
	raw, err := drawPDF(ctx, "-F", "png", "-r", "360", "-w", "10000", "-h", "10000", "-o", "-", path, strconv.Itoa(page))
	if raw == nil {
		return "", err
	}
	image, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image, &jpeg.Options{Quality: 95}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encoded.Bytes()), nil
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

type slide struct {
	display int
	text    string
}

func imageMessage(text, encoded string) llm.Message {
	image := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + encoded, "detail": "high"}}
	if text == "" {
		return llm.Message{"role": "user", "content": []any{image}}
	}
	return llm.Message{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}, image}}
}

func (s *Service) interpretSlide(ctx context.Context, p *runProgress, settings api.PipelineExecutionSettingsDTO, encoded, extracted, previous, lectureName, lang string) (slide, error) {
	result, err := s.describeSlide(ctx, p, settings, encoded, previous, lectureName, lang)
	if errors.Is(err, llm.ErrContentFiltered) && previous != "" {
		result, err = s.describeSlide(ctx, p, settings, encoded, "", lectureName, lang)
	}
	if errors.Is(err, llm.ErrContentFiltered) {
		text := extracted
		if strings.TrimSpace(text) == "" {
			text = noSlideContent
		}
		return slide{display: -1, text: text}, nil
	}
	if err != nil {
		return slide{}, stableFailure(ctx, visionFailed, "Could not interpret a PDF slide.", err)
	}

	prompt := fmt.Sprintf(mergeSlidePrompt, extracted, result.text)
	merged, err := s.think(ctx, p, llm.ChatRequest{
		Role: role(settings, pdfPipeline, "chat"), PipelineID: billingPages, Temperature: api.Ptr(0.2), MaxTokens: emergencyMaxTokens,
		Messages: []llm.Message{{"role": "system", "content": prompt}},
	})
	if errors.Is(err, llm.ErrContentFiltered) || (err == nil && merged == "") {
		merged = extracted + "\n" + result.text
	} else if err != nil {
		return slide{}, stableFailure(ctx, pageFailed, "Could not merge the text and description of a PDF slide.", err)
	}
	result.text = cleanSlideText(merged)
	return result, nil
}

func (s *Service) describeSlide(ctx context.Context, p *runProgress, settings api.PipelineExecutionSettingsDTO, encoded, previous, lectureName, lang string) (slide, error) {
	contextText := "Lecture title: " + lectureName + "\n\n"
	if previous == "" {
		contextText += "There is no previous slide."
	} else {
		contextText += "Text of the previous slide:\n" + previous
	}
	request := llm.ChatRequest{
		Role: role(settings, pdfPipeline, "chat"), PipelineID: billingPages, Temperature: api.Ptr(0.0),
		ResponseFormat: map[string]any{"type": "json_object"},
		Messages: []llm.Message{
			{"role": "system", "content": fmt.Sprintf(slideVisionPrompt, lang)},
			imageMessage(contextText, encoded),
		},
	}
	attempts := max(1, s.cfg.LectureIngestion.VisionMaxAttempts)
	var lastError error
	for attempt := 0; attempt < attempts; attempt++ {
		response, err := s.think(ctx, p, request)
		if err == nil {
			result, err := parseSlide(response)
			if err == nil {
				return result, nil
			}
			lastError = err
			continue
		}
		if ctx.Err() != nil {
			return slide{}, ctx.Err()
		}
		if errors.Is(err, llm.ErrContentFiltered) {
			return slide{}, err
		}
		lastError = err
		if attempt+1 < attempts {
			if err := wait(ctx, time.Second<<min(attempt, 3)); err != nil {
				return slide{}, err
			}
		}
	}
	return slide{}, fmt.Errorf("slide interpretation failed after %d attempts: %w", attempts, lastError)
}

func parseSlide(response string) (slide, error) {
	var value struct {
		Number      json.RawMessage `json:"display_page_number"`
		Description string          `json:"academic_description"`
	}
	if err := json.Unmarshal([]byte(withoutFence(response)), &value); err != nil {
		return slide{}, err
	}
	description := strings.TrimSpace(value.Description)
	if description == "" {
		return slide{}, errors.New("vision response has no academic_description")
	}
	number := -1
	if len(value.Number) > 0 {
		parsed, err := strconv.Atoi(strings.Trim(string(value.Number), "\""))
		if err != nil {
			return slide{}, fmt.Errorf("invalid display_page_number: %w", err)
		}
		number = parsed
	}
	return slide{number, description}, nil
}

func withoutFence(text string) string {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	return strings.TrimSpace(strings.TrimSuffix(text, "```"))
}

func assessPages(chunks map[int][]string) (float64, []string) {
	if len(chunks) == 0 {
		return 0, []string{"no chunks"}
	}
	kinds := []string{"empty", "thin", "garbled"}
	pages := make([][]int, len(kinds))
	for page, pieces := range chunks {
		text := strings.TrimSpace(strings.Join(pieces, ""))
		switch {
		case text == "":
			pages[0] = append(pages[0], page)
		case utf8.RuneCountInString(text) < 80:
			pages[1] = append(pages[1], page)
		case readableFraction(text) < 0.5:
			pages[2] = append(pages[2], page)
		}
	}
	flags := make([]string, 0, len(kinds))
	bad := 0
	for i, group := range pages {
		if len(group) == 0 {
			continue
		}
		slices.Sort(group)
		numbers := make([]string, len(group))
		for j, page := range group {
			numbers[j] = strconv.Itoa(page)
		}
		flags = append(flags, kinds[i]+" pages: ["+strings.Join(numbers, ", ")+"]")
		bad += len(group)
	}
	score := float64(len(chunks)-bad) / float64(len(chunks))
	return math.RoundToEven(score*10000) / 10000, flags
}
