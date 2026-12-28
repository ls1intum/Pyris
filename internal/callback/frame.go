package callback

// This file defines the JSON fields of each pipeline.

import (
	"maps"

	"github.com/ls1intum/Pyris/internal/llm"
)

// The names of the pipelines that this package treats differently in several
// places, or that other packages need as well. The name is a part of the
// callback address and the name of the run in the log. internal/server passes
// the names of the other pipelines as text, and [Sender.frame] lists them.
const (
	// PipelineIngestion is the ingestion and deletion of lecture units.
	PipelineIngestion = "ingestion"
	// PipelineFAQ is the ingestion and deletion of FAQs.
	PipelineFAQ = "faqs"
	// PipelineChat is the chat with a student.
	PipelineChat = "chat"
	// PipelineGlobalSearch is the answer to a global search.
	PipelineGlobalSearch = "global-search"
)

// frame returns a complete message with the given fields.
//
// It starts with the empty value of every field that Artemis expects from this
// pipeline. Null and an empty list are not the same there: a missing result is
// null, but the sources of a search must be a list. Then come the fields that
// belong to every message, then those that could not be delivered before, and
// then the new ones.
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
