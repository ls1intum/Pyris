package callback

import (
	"maps"

	"github.com/ls1intum/Pyris/internal/llm"
)

const (
	PipelineIngestion    = "ingestion"
	PipelineFAQ          = "faqs"
	PipelineChat         = "chat"
	PipelineGlobalSearch = "global-search"
)

// Defaults match the endpoint-specific status DTOs. In particular a null
// result is not an empty chat answer, and search arrays must not be null.
func (s *Sender) frame(fields Fields) Fields {
	frame := Fields{"runState": "RUNNING", "error": nil, "tokens": []llm.Usage{}, "result": nil}
	switch s.pipeline {
	case PipelineChat:
		for _, name := range []string{"final", "partialResult", "partialSeq", "sessionTitle", "activities", "activitySeq", "messageActivities", "suggestedContext", "compaction"} {
			frame[name] = nil
		}
		frame["suggestions"] = []string{}
	case PipelineGlobalSearch:
		for _, name := range []string{"answer", "partialResult", "partialSeq", "stage"} {
			frame[name] = nil
		}
		for _, name := range []string{"sources", "entitySources", "stageSources", "citationSourceTypes"} {
			frame[name] = []any{}
		}
	case PipelineIngestion, PipelineFAQ:
		for _, name := range []string{"id", "displayPageNumbers", "stageName", "stageProgress", "stageTotal"} {
			frame[name] = nil
		}
	case "tutor-suggestion":
		frame["artifact"] = nil
	case "autonomous-tutor":
		frame["confidence"] = nil
	case "struggle-intervention":
		for _, name := range []string{"action", "confidence", "rationale", "anchor_file", "anchor_line", "inline_hint", "resolved", "closing_sentence", "episode_label"} {
			frame[name] = nil
		}
	case "competency-extraction":
		frame["result"] = []any{}
	case "rewriting":
		frame["result"], frame["improvement"] = "", ""
		frame["suggestions"], frame["inconsistencies"] = []string{}, []string{}
	case "inconsistency-check":
		frame["result"] = ""
	}
	maps.Copy(frame, s.stickyFields)
	maps.Copy(frame, s.undeliveredFields)
	maps.Copy(frame, fields)
	if usage, ok := frame["tokens"].([]llm.Usage); ok && usage == nil {
		frame["tokens"] = []llm.Usage{}
	}
	return frame
}
