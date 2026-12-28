package transcript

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

const transcriptSummaryPrompt = `You are an excellent tutor with deep expertise in computer science and practical applications,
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

const transcriptFailed = "TRANSCRIPT_INGESTION_FAILED"

var Properties = []string{
	"page_number", "content_fingerprint", "ingestion_run_id", "segment_text",
	"segment_start_time", "segment_end_time", "segment_summary", "language",
}

type Plan struct {
	courseindex.Replacement
	Language string
	Groups   []Group
}

type Group struct {
	Slide    int
	Segments []api.TranscriptionSegmentDTO
}

func GroupBySlide(transcript *api.TranscriptionDTO) []Group {
	if transcript == nil {
		return nil
	}
	var groups []Group
	groupIndex := make(map[int]int)
	for _, segment := range api.Value(transcript.Segments) {
		page := api.Value(segment.SlideNumber)
		i, exists := groupIndex[page]
		if !exists {
			i = len(groups)
			groupIndex[page] = i
			groups = append(groups, Group{Slide: page})
		}
		groups[i].Segments = append(groups[i].Segments, segment)
	}
	return groups
}

type Preparer struct {
	Config *config.Config
	Models job.Models
	Index  courseindex.Store
}

func (s *Preparer) Prepare(ctx context.Context, p *job.Progress, key courseindex.Owner, req api.IngestionPipelineExecutionDto, runID string) (Plan, error) {
	unit := req.PyrisLectureUnit
	old, capped, err := s.Index.Owned(ctx, vector.LectureTranscriptions, key, vector.Filter{}, s.Index.RowLimit(), Properties...)
	if err != nil {
		return Plan{}, job.Failure(ctx, transcriptFailed, "Could not read the indexed transcript.", err)
	}
	if capped {
		return Plan{}, job.Failure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire transcript page range.", fmt.Errorf("transcript lookup reached its row limit"))
	}
	result := Plan{Replacement: courseindex.Replacement{Stored: old}, Groups: GroupBySlide(unit.Transcription)}
	if unit.Transcription != nil && unit.Transcription.Segments != nil {
		result.Language = api.Value(unit.Transcription.Language)
		if result.Language == "" {
			result.Language = "en"
		}
	}
	if len(result.Groups) == 0 {
		result.Replaced = len(old) > 0
		return result, nil
	}
	if !api.Value(unit.ForceReingest) && unit.ContentFingerprint != nil &&
		Complete(old, result.Groups, unit.ContentFingerprint) {
		return result, nil
	}

	result.Replaced = true
	embedModel := job.Role(req.Settings, job.TranscriptPipeline, "embedding")
	p.Stage("transcript-chunking", 0, len(result.Groups))
	for i, group := range result.Groups {
		chunks, err := s.splitTranscript(ctx, embedModel, group)
		if err != nil {
			return Plan{}, job.Failure(ctx, transcriptFailed, "Could not split the lecture transcript.", err)
		}
		for _, chunk := range chunks {
			properties := key.Properties()
			properties["page_number"] = group.Slide
			properties["language"] = result.Language
			properties["segment_start_time"] = chunk.StartTime
			properties["segment_end_time"] = chunk.EndTime
			properties["segment_text"] = chunk.Text
			properties["content_fingerprint"] = unit.ContentFingerprint
			properties["ingestion_run_id"] = runID
			result.Prepared = append(result.Prepared, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
		p.Stage("transcript-chunking", i+1, len(result.Groups))
	}

	summaries, err := job.Parallel(ctx, len(result.Prepared), s.Config.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			text, _ := result.Prepared[i].Properties["segment_text"].(string)
			return p.Summarize(ctx, s.Models, job.Role(req.Settings, job.TranscriptPipeline, "chat"), job.TranscriptBilling,
				fmt.Sprintf(transcriptSummaryPrompt, api.Value(unit.LectureName), text))
		},
		func(done int) { p.Stage("transcript-summaries", done, len(result.Prepared)) },
	)
	if err != nil {
		return Plan{}, job.Failure(ctx, transcriptFailed, "Could not summarize the lecture transcript.", err)
	}
	for i, summary := range summaries {
		result.Prepared[i].Properties["segment_summary"] = summary
	}
	if err := job.EmbedObjects(ctx, s.Models, p, "transcript-embedding", embedModel, result.Prepared, "segment_text"); err != nil {
		return Plan{}, job.Failure(ctx, transcriptFailed, "Could not embed the lecture transcript.", err)
	}
	return result, nil
}
