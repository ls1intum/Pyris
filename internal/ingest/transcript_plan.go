package ingest

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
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

const (
	transcriptPipeline = "transcription_ingestion_pipeline"
	billingTranscript  = "IRIS_VIDEO_TRANSCRIPTION_INGESTION"
	transcriptFailed   = "TRANSCRIPT_INGESTION_FAILED"
)

var transcriptProperties = []string{
	"page_number", "content_fingerprint", "ingestion_run_id", "segment_text",
	"segment_start_time", "segment_end_time", "segment_summary", "language",
}

type transcriptPlan struct {
	sourcePlan
	language string
	groups   []transcriptGroup
}

type transcriptGroup struct {
	page     int
	segments []api.TranscriptionSegmentDTO
}

func transcriptGroups(transcript *api.TranscriptionDTO) []transcriptGroup {
	if transcript == nil {
		return nil
	}
	var groups []transcriptGroup
	groupIndex := make(map[int]int)
	for _, segment := range api.Value(transcript.Segments) {
		page := api.Value(segment.SlideNumber)
		i, exists := groupIndex[page]
		if !exists {
			i = len(groups)
			groupIndex[page] = i
			groups = append(groups, transcriptGroup{page: page})
		}
		groups[i].segments = append(groups[i].segments, segment)
	}
	return groups
}

func (s *Service) prepareTranscript(ctx context.Context, p *runProgress, key identity, req api.IngestionPipelineExecutionDto, runID string) (transcriptPlan, error) {
	unit := req.PyrisLectureUnit
	old, capped, err := s.ownedRows(ctx, vector.LectureTranscriptions, key, vector.Filter{}, s.scanLimit(), transcriptProperties...)
	if err != nil {
		return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not read the indexed transcript.", err)
	}
	if capped {
		return transcriptPlan{}, stableFailure(ctx, "PAGE_RANGE_FETCH_CAPPED", "Could not confirm the entire transcript page range.", fmt.Errorf("transcript lookup reached its row limit"))
	}
	result := transcriptPlan{sourcePlan: sourcePlan{old: old}, groups: transcriptGroups(unit.Transcription)}
	if unit.Transcription != nil && unit.Transcription.Segments != nil {
		result.language = api.Value(unit.Transcription.Language)
		if result.language == "" {
			result.language = "en"
		}
	}
	if len(result.groups) == 0 {
		result.replaced = len(old) > 0
		return result, nil
	}
	if !api.Value(unit.ForceReingest) && unit.ContentFingerprint != nil &&
		completeTranscript(old, result.groups, unit.ContentFingerprint) {
		return result, nil
	}

	result.replaced = true
	embedModel := role(req.Settings, transcriptPipeline, "embedding")
	p.stage("transcript-chunking", 0, len(result.groups))
	for i, group := range result.groups {
		chunks, err := s.splitTranscript(ctx, embedModel, group)
		if err != nil {
			return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not split the lecture transcript.", err)
		}
		for _, chunk := range chunks {
			properties := key.ownedProperties()
			properties["page_number"] = group.page
			properties["language"] = result.language
			properties["segment_start_time"] = chunk.StartTime
			properties["segment_end_time"] = chunk.EndTime
			properties["segment_text"] = chunk.Text
			properties["content_fingerprint"] = unit.ContentFingerprint
			properties["ingestion_run_id"] = runID
			result.objects = append(result.objects, vector.Object{ID: uuid.NewString(), Properties: properties})
		}
		p.stage("transcript-chunking", i+1, len(result.groups))
	}

	summaries, err := parallel(ctx, len(result.objects), s.cfg.LectureIngestion.SegmentSummaryConcurrency,
		func(ctx context.Context, i int) (string, error) {
			text, _ := result.objects[i].Properties["segment_text"].(string)
			return s.summarize(ctx, p, role(req.Settings, transcriptPipeline, "chat"), billingTranscript,
				fmt.Sprintf(transcriptSummaryPrompt, api.Value(unit.LectureName), text))
		},
		func(done int) { p.stage("transcript-summaries", done, len(result.objects)) },
	)
	if err != nil {
		return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not summarize the lecture transcript.", err)
	}
	for i, summary := range summaries {
		result.objects[i].Properties["segment_summary"] = summary
	}
	if err := s.embedObjects(ctx, p, "transcript-embedding", embedModel, result.objects, "segment_text"); err != nil {
		return transcriptPlan{}, stableFailure(ctx, transcriptFailed, "Could not embed the lecture transcript.", err)
	}
	return result, nil
}
