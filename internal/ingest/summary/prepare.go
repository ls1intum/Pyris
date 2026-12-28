package summary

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

const billingSummary = "IRIS_LECTURE_SUMMARY_PIPELINE"

var Properties = []string{"page_number", "display_page_number", "content_fingerprint", "segment_summary", "hidden_until"}

type Plan struct {
	Segments courseindex.Replacement
	Text     string
	Vector   []float32
	minPage  int
	maxPage  int
}

type Preparer struct {
	Config *config.Config
	Models job.Models
	Index  courseindex.Store
}

func (s *Preparer) Prepare(ctx context.Context, p *job.Progress, key courseindex.Owner, req api.IngestionPipelineExecutionDto, pdf slides.Plan, transcript transcript.Plan, previous vector.Hit) (Plan, error) {
	out := Plan{}
	unit := req.PyrisLectureUnit
	switch {
	case pdf.Present:
		out.minPage, out.maxPage = 1, len(pdf.DisplayNumbers)
	case len(transcript.Groups) != 0:
		out.minPage, out.maxPage = transcript.Groups[0].Slide, transcript.Groups[0].Slide
		for _, group := range transcript.Groups {
			out.minPage, out.maxPage = min(out.minPage, group.Slide), max(out.maxPage, group.Slide)
		}
	default:
		return out, job.Failure(ctx, "NO_INGESTIBLE_CONTENT", "The lecture unit has neither PDF pages nor transcript segments.", fmt.Errorf("lecture unit %d has no content", key.UnitID))
	}
	// The range includes gaps for transcript-only units, as in the stored
	// lecture records. A malformed printed number must not expand it beyond
	// the same row limit that bounds the ingestion audit.
	span := uint64(out.maxPage) - uint64(out.minPage) + 1
	if span == 0 || span >= uint64(s.Index.RowLimit()) {
		return out, job.Failure(ctx, "PAGE_RANGE_FETCH_CAPPED", "The lecture unit's slide range is too large to verify.", fmt.Errorf("lecture unit %d: page range %d..%d", key.UnitID, out.minPage, out.maxPage))
	}
	old, capped, err := s.Index.Owned(ctx, vector.LectureUnitSegments, key, vector.Filter{}, s.Index.RowLimit(), Properties...)
	if err != nil {
		return out, job.Failure(ctx, job.AuditFailed, "Could not read the indexed slide summaries.", err)
	}
	if capped {
		return out, job.Failure(ctx, job.AuditFailed, "Could not verify the indexed slide summaries.", fmt.Errorf("segment lookup reached the row limit"))
	}
	out.Segments.Stored = old

	if !pdf.Replaced && !transcript.Replaced && canReuseSummary(previous, pdf, transcript, out, unit.ContentFingerprint) {
		stored, err := s.Index.DB.Get(ctx, vector.LectureUnits, previous.ID)
		if err != nil {
			return out, job.Failure(ctx, job.AuditFailed, "Could not read the indexed lecture unit.", err)
		}
		summary, _ := stored.Properties["lecture_unit_summary"].(string)
		embedding := stored.Vectors["default"]
		if len(embedding) == 0 {
			embedding = stored.Vector
		}
		if summary != "" && len(embedding) != 0 {
			out.Text, out.Vector = summary, embedding
			return out, nil
		}
	}

	chunksByPage := rowsByPage(pdf.Current())
	transcriptByPage := rowsByPage(transcript.Current())
	for _, rows := range transcriptByPage {
		orderedTranscriptRows(rows)
	}
	lecture, course := api.Value(unit.LectureName), api.Value(unit.CourseName)
	count := int(span)
	summaries, err := job.Parallel(ctx, count, s.Config.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			page := out.minPage + i
			display := page
			if pdf.Present {
				display = pdf.DisplayNumbers[page-1]
			}
			slides := rowText(chunksByPage[page], "page_text_content")
			spoken := ""
			if !pdf.Present || display > 0 {
				spoken = rowText(transcriptByPage[display], "segment_text")
			}
			return p.Summarize(ctx, s.Models, job.Role(req.Settings, "lecture_unit_segment_summary_pipeline", "chat"), billingSummary,
				fmt.Sprintf(segmentSummaryPrompt, lecture, course, spoken, slides))
		},
		func(done int) { p.Stage("segment-summaries", done, count) },
	)
	if err != nil {
		return out, job.Failure(ctx, job.WriteFailed, "Could not summarize the lecture slides.", err)
	}

	out.Segments.Replaced = true
	for i, summary := range summaries {
		page := out.minPage + i
		display := page
		if pdf.Present {
			display = pdf.DisplayNumbers[page-1]
		}
		properties := key.Properties()
		properties["page_number"] = page
		properties["display_page_number"] = display
		properties["segment_summary"] = summary
		properties["content_fingerprint"] = unit.ContentFingerprint
		out.Segments.Prepared = append(out.Segments.Prepared, vector.Object{ID: segmentUUID(key, page), Properties: properties})
	}
	embedRole := job.Role(req.Settings, "lecture_unit_segment_summary_pipeline", "embedding")
	// The Python segment pipeline always resolves this role against the remote
	// embedding preset. Keep query and stored vector dimensions consistent.
	embedRole.Local = false
	if err := job.EmbedObjects(ctx, s.Models, nil, "", embedRole, out.Segments.Prepared, "segment_summary"); err != nil {
		return out, job.Failure(ctx, job.WriteFailed, "Could not embed the lecture slide summaries.", err)
	}

	out.Text, err = p.Summarize(ctx, s.Models, job.Role(req.Settings, "lecture_unit_summary_pipeline", "chat"), billingSummary,
		fmt.Sprintf(unitSummaryPrompt, lecture, course, strings.Join(summaries, "\n")+"\n"))
	if err != nil {
		return out, job.Failure(ctx, job.WriteFailed, "Could not summarize the lecture unit.", err)
	}
	properties := map[string]any{"lecture_unit_summary": out.Text}
	prepared := []vector.Object{{Properties: properties}}
	if err := job.EmbedObjects(ctx, s.Models, nil, "", job.Role(req.Settings, "lecture_unit_pipeline", "embedding"), prepared, "lecture_unit_summary"); err != nil {
		return out, job.Failure(ctx, job.WriteFailed, "Could not embed the lecture unit summary.", err)
	}
	out.Vector = prepared[0].Vector
	return out, nil
}
