package summary

// This file writes the summaries.

import (
	"context"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/ingest/transcript"
	"github.com/ls1intum/Pyris/internal/vector"
)

// segmentSummaryPrompt asks for the summary of a slide. Its parameters are the
// names of the lecture and the course, what was said, and the text of the
// slide.
const segmentSummaryPrompt = `You are an excellent tutor with deep expertise in computer science and practical applications,
teaching at the university level.
A snippet of the spoken content and the content of the matching slide, the professor is talking about, of the lecture %s in the course %s will be given to you.
Please accurately follow the instructions below.
1. If either slide content or transcription content is empty only summarize the content you are given.
2.1. Otherwise combine the information of the transcription and the slide
2.2. Summarize the combined information in a clear and accurate manner.
3. Do not add additional information.
4. Only answer in complete sentences.
5. Keep the summary under 1,000 words.
This is the content of the transcription:
%s
This is the content of the slide:
%s
`

// unitSummaryPrompt asks for the summary of a unit. Its parameters are the
// names of the lecture and the course, and the summaries of the slides.
const unitSummaryPrompt = `You are an excellent tutor with deep expertise in computer science and practical applications,
teaching at the university level.
Summaries of the lecture %s in the course %s will be given to you.
Please accurately follow the instructions below.
1. Summarize the combined information in a clear and accurate manner.
2. Do not add additional information.
3. Only answer in complete sentences.
4. Keep the summary under 1,000 words.
This is summary of the lecture:
%s
`

// summaryBilling is the name under which Artemis books the cost.
const summaryBilling = "IRIS_LECTURE_SUMMARY_PIPELINE"

// Properties are the properties that [IsComplete] needs.
var Properties = []string{"page_number", "display_page_number", "content_fingerprint", "segment_summary", "hidden_until"}

// Plan is the result of [Preparer.Prepare].
type Plan struct {
	// Segments are the summaries of the slides.
	Segments courseindex.Replacement
	// Text is the summary of the unit.
	Text string
	// Vector is the vector of Text.
	Vector []float32
	// minPage is the first page that needs a summary: 1 for a PDF, otherwise
	// the smallest printed number in the transcript.
	minPage int
	// maxPage is the last page.
	maxPage int
}

// Preparer prepares the summaries of a unit. It has no state.
type Preparer struct {
	Config *config.Config
	Models job.Models
	Index  courseindex.Store
}

// Prepare returns the summaries for a unit. storedUnit is the row of the unit
// before this run, or empty if there was none.
func (p *Preparer) Prepare(ctx context.Context, progress *job.Progress, owner courseindex.Owner, request api.IngestionPipelineExecutionDto, slidePlan slides.Plan, transcriptPlan transcript.Plan, storedUnit vector.Hit) (Plan, error) {
	plan := Plan{}
	unit := request.PyrisLectureUnit
	switch {
	case slidePlan.HasPDF:
		plan.minPage, plan.maxPage = 1, len(slidePlan.DisplayNumbers)
	case len(transcriptPlan.Groups) != 0:
		plan.minPage, plan.maxPage = transcriptPlan.Groups[0].SlideNumber, transcriptPlan.Groups[0].SlideNumber
		for _, group := range transcriptPlan.Groups {
			plan.minPage, plan.maxPage = min(plan.minPage, group.SlideNumber), max(plan.maxPage, group.SlideNumber)
		}
	default:
		return plan, job.Failure(ctx, "NO_INGESTIBLE_CONTENT", "The lecture unit has neither PDF pages nor transcript segments.", fmt.Errorf("lecture unit %d has no content", owner.UnitID))
	}
	// Every number in the range gets a row, even if the video never shows it. A
	// wrong number could make the range huge. It has to stay below the limit for
	// reading rows, because the unit could not be checked otherwise.
	span := uint64(plan.maxPage) - uint64(plan.minPage) + 1
	if span == 0 || span >= uint64(p.Index.RowLimit()) {
		return plan, job.Failure(ctx, "PAGE_RANGE_FETCH_CAPPED", "The lecture unit's slide range is too large to verify.", fmt.Errorf("lecture unit %d: page range %d..%d", owner.UnitID, plan.minPage, plan.maxPage))
	}
	storedSegments, capped, err := p.Index.Owned(ctx, vector.LectureUnitSegments, owner, vector.Filter{}, p.Index.RowLimit(), Properties...)
	if err != nil {
		return plan, job.Failure(ctx, job.AuditFailed, "Could not read the indexed slide summaries.", err)
	}
	if capped {
		return plan, job.Failure(ctx, job.AuditFailed, "Could not verify the indexed slide summaries.", fmt.Errorf("segment lookup reached the row limit"))
	}
	plan.Segments.Stored = storedSegments

	if !slidePlan.Replaced && !transcriptPlan.Replaced && canReuseSummary(storedUnit, slidePlan, transcriptPlan, plan, unit.ContentFingerprint) {
		currentUnit, err := p.Index.DB.Get(ctx, vector.LectureUnits, storedUnit.ID)
		if err != nil {
			return plan, job.Failure(ctx, job.AuditFailed, "Could not read the indexed lecture unit.", err)
		}
		summary, _ := currentUnit.Properties["lecture_unit_summary"].(string)
		// Older collections have one vector without a name.
		storedVector := currentUnit.Vectors["default"]
		if len(storedVector) == 0 {
			storedVector = currentUnit.Vector
		}
		if summary != "" && len(storedVector) != 0 {
			plan.Text, plan.Vector = summary, storedVector
			return plan, nil
		}
	}

	slideRows := rowsByPage(slidePlan.Current())
	transcriptRows := rowsByPage(transcriptPlan.Current())
	for _, rows := range transcriptRows {
		sortByStartTime(rows)
	}
	lectureName, courseName := api.Value(unit.LectureName), api.Value(unit.CourseName)
	pageCount := int(span)
	summaries, err := job.Parallel(ctx, pageCount, p.Config.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			// The transcript belongs to the printed number and the text to the
			// position. Without a PDF, there is only the printed number.
			page := plan.minPage + i
			displayNumber := page
			if slidePlan.HasPDF {
				displayNumber = slidePlan.DisplayNumbers[page-1]
			}
			slideText := joinTexts(slideRows[page], "page_text_content")
			spokenText := ""
			if !slidePlan.HasPDF || displayNumber > 0 {
				spokenText = joinTexts(transcriptRows[displayNumber], "segment_text")
			}
			return progress.Summarize(ctx, p.Models, job.ModelRole(request.Settings, "lecture_unit_segment_summary_pipeline", "chat"), summaryBilling,
				fmt.Sprintf(segmentSummaryPrompt, lectureName, courseName, spokenText, slideText))
		},
		func(done int) { progress.ReportStageProgress("segment-summaries", done, pageCount) },
	)
	if err != nil {
		return plan, job.Failure(ctx, job.WriteFailed, "Could not summarize the lecture slides.", err)
	}

	plan.Segments.Replaced = true
	for i, summary := range summaries {
		page := plan.minPage + i
		displayNumber := page
		if slidePlan.HasPDF {
			displayNumber = slidePlan.DisplayNumbers[page-1]
		}
		properties := owner.Properties()
		properties["page_number"] = page
		properties["display_page_number"] = displayNumber
		properties["segment_summary"] = summary
		properties["content_fingerprint"] = unit.ContentFingerprint
		plan.Segments.Prepared = append(plan.Segments.Prepared, vector.Object{ID: segmentID(owner, page), Properties: properties})
	}
	embeddingRole := job.ModelRole(request.Settings, "lecture_unit_segment_summary_pipeline", "embedding")
	// All stored summaries have a vector of the cloud model, and vectors of two
	// models cannot be compared.
	embeddingRole.Local = false
	if err := job.EmbedObjects(ctx, p.Models, nil, "", embeddingRole, plan.Segments.Prepared, "segment_summary"); err != nil {
		return plan, job.Failure(ctx, job.WriteFailed, "Could not embed the lecture slide summaries.", err)
	}

	plan.Text, err = progress.Summarize(ctx, p.Models, job.ModelRole(request.Settings, "lecture_unit_summary_pipeline", "chat"), summaryBilling,
		fmt.Sprintf(unitSummaryPrompt, lectureName, courseName, strings.Join(summaries, "\n")+"\n"))
	if err != nil {
		return plan, job.Failure(ctx, job.WriteFailed, "Could not summarize the lecture unit.", err)
	}
	properties := map[string]any{"lecture_unit_summary": plan.Text}
	prepared := []vector.Object{{Properties: properties}}
	if err := job.EmbedObjects(ctx, p.Models, nil, "", job.ModelRole(request.Settings, "lecture_unit_pipeline", "embedding"), prepared, "lecture_unit_summary"); err != nil {
		return plan, job.Failure(ctx, job.WriteFailed, "Could not embed the lecture unit summary.", err)
	}
	plan.Vector = prepared[0].Vector
	return plan, nil
}
