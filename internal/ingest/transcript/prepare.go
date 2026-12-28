package transcript

// This file prepares the rows of a transcript.

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/vector"
)

// summaryPrompt asks for the summary of a chunk. Its parameters are the name of
// the lecture and the text.
const summaryPrompt = `You are an excellent tutor with deep expertise in computer science and practical applications,
teaching at the university level.
A snippet of the spoken content of one lecture of the lecture %s will be given to you.
Please accurately follow the instructions below.
1. Summarize the information in a clear and accurate manner.
2. Do not add additional information.
3. Only answer in complete sentences.
4. Keep the summary under 1,000 words.
This is the text you should summarize:
%s
`

// transcriptFailed is the code for a failure in this package. Artemis stores
// it, so it must not change.
const transcriptFailed = "TRANSCRIPT_INGESTION_FAILED"

// Properties are the properties that [IsComplete] and package summary need.
var Properties = []string{
	"page_number", "content_fingerprint", "ingestion_run_id", "segment_text",
	"segment_start_time", "segment_end_time", "segment_summary", "language",
}

// Plan is the result of [Preparer.Prepare]. The rows are in the embedded
// Replacement.
type Plan struct {
	courseindex.Replacement
	// Language is the language that was spoken, or an empty string without a
	// transcript.
	Language string
	// Groups is empty if the unit has no transcript.
	Groups []Group
}

// Group contains everything that was said about one slide.
type Group struct {
	// SlideNumber is the printed number, or -1 if the video shows none.
	SlideNumber int
	// Segments are in the order of the transcript. There can be a gap between
	// them, because the lecturer can go back to a slide.
	Segments []api.TranscriptionSegmentDTO
}

// groupBySlide groups the segments of a transcript. The groups have the order
// in which the slides appear first.
func groupBySlide(transcript *api.TranscriptionDTO) []Group {
	if transcript == nil {
		return nil
	}
	var groups []Group
	groupIndex := make(map[int]int)
	for _, segment := range api.Value(transcript.Segments) {
		slideNumber := api.Value(segment.SlideNumber)
		i, exists := groupIndex[slideNumber]
		if !exists {
			i = len(groups)
			groupIndex[slideNumber] = i
			groups = append(groups, Group{SlideNumber: slideNumber})
		}
		groups[i].Segments = append(groups[i].Segments, segment)
	}
	return groups
}

// Preparer prepares the transcript of a unit. It has no state.
type Preparer struct {
	Config *config.Config
	Models job.Models
	Index  courseindex.Store
}

// Prepare returns the plan for the transcript in request. runID marks the new
// rows.
func (p *Preparer) Prepare(ctx context.Context, progress *job.Progress, owner courseindex.Owner, request api.IngestionPipelineExecutionDto, runID string) (Plan, error) {
	unit := request.PyrisLectureUnit
	stored, capped, err := p.Index.Owned(ctx, vector.LectureTranscriptions, owner, vector.Filter{}, p.Index.RowLimit(), Properties...)
	if err != nil {
		return Plan{}, job.Failure(ctx, transcriptFailed, "Could not read the indexed transcript.", err)
	}
	if capped {
		return Plan{}, job.Failure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire transcript page range.", fmt.Errorf("transcript lookup reached its row limit"))
	}
	plan := Plan{Replacement: courseindex.Replacement{Stored: stored}, Groups: groupBySlide(unit.Transcription)}
	if unit.Transcription != nil && unit.Transcription.Segments != nil {
		plan.Language = api.Value(unit.Transcription.Language)
		if plan.Language == "" {
			plan.Language = "en"
		}
	}
	if len(plan.Groups) == 0 {
		plan.Replaced = len(stored) > 0
		return plan, nil
	}
	if !api.Value(unit.ForceReingest) && unit.ContentFingerprint != nil &&
		IsComplete(stored, plan.Groups, unit.ContentFingerprint) {
		return plan, nil
	}

	plan.Replaced = true
	embeddingRole := job.ModelRole(request.Settings, job.TranscriptPipeline, "embedding")
	progress.ReportStageProgress("transcript-chunking", 0, len(plan.Groups))
	for i, group := range plan.Groups {
		chunks, err := p.splitByTopic(ctx, embeddingRole, group)
		if err != nil {
			return Plan{}, job.Failure(ctx, transcriptFailed, "Could not split the lecture transcript.", err)
		}
		for _, chunk := range chunks {
			properties := owner.Properties()
			properties["page_number"] = group.SlideNumber
			properties["language"] = plan.Language
			properties["segment_start_time"] = chunk.StartTime
			properties["segment_end_time"] = chunk.EndTime
			properties["segment_text"] = chunk.Text
			properties["content_fingerprint"] = unit.ContentFingerprint
			properties["ingestion_run_id"] = runID
			plan.Prepared = append(plan.Prepared, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
		progress.ReportStageProgress("transcript-chunking", i+1, len(plan.Groups))
	}

	summaries, err := job.Parallel(ctx, len(plan.Prepared), p.Config.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			text, _ := plan.Prepared[i].Properties["segment_text"].(string)
			return progress.Summarize(ctx, p.Models, job.ModelRole(request.Settings, job.TranscriptPipeline, "chat"), job.TranscriptBilling,
				fmt.Sprintf(summaryPrompt, api.Value(unit.LectureName), text))
		},
		func(done int) { progress.ReportStageProgress("transcript-summaries", done, len(plan.Prepared)) },
	)
	if err != nil {
		return Plan{}, job.Failure(ctx, transcriptFailed, "Could not summarize the lecture transcript.", err)
	}
	for i, summary := range summaries {
		plan.Prepared[i].Properties["segment_summary"] = summary
	}
	if err := job.EmbedObjects(ctx, p.Models, progress, "transcript-embedding", embeddingRole, plan.Prepared, "segment_text"); err != nil {
		return Plan{}, job.Failure(ctx, transcriptFailed, "Could not embed the lecture transcript.", err)
	}
	return plan, nil
}
