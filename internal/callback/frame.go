package callback

import (
	"maps"

	"github.com/ls1intum/Pyris/internal/llm"
)

const (
	Ingestion    = "ingestion"
	FAQ          = "faqs"
	Chat         = "chat"
	GlobalSearch = "global-search"
)

// Defaults match the endpoint-specific status DTOs. In particular a null
// result is not an empty chat answer, and search arrays must not be null.
func (s *Sender) frame(fields Fields) Fields {
	f := Fields{"runState": "RUNNING", "error": nil, "tokens": []llm.Usage{}, "result": nil}
	switch s.feature {
	case Chat:
		for _, k := range []string{"final", "partialResult", "partialSeq", "sessionTitle", "activities", "activitySeq", "messageActivities", "suggestedContext", "compaction"} {
			f[k] = nil
		}
		f["suggestions"] = []string{}
	case GlobalSearch:
		for _, k := range []string{"answer", "partialResult", "partialSeq", "stage"} {
			f[k] = nil
		}
		for _, k := range []string{"sources", "entitySources", "stageSources", "citationSourceTypes"} {
			f[k] = []any{}
		}
	case Ingestion, FAQ:
		for _, k := range []string{"id", "displayPageNumbers", "stageName", "stageProgress", "stageTotal"} {
			f[k] = nil
		}
	case "tutor-suggestion":
		f["artifact"] = nil
	case "autonomous-tutor":
		f["confidence"] = nil
	case "struggle-intervention":
		for _, k := range []string{"action", "confidence", "rationale", "anchor_file", "anchor_line", "inline_hint", "resolved", "closing_sentence", "episode_label"} {
			f[k] = nil
		}
	case "competency-extraction":
		f["result"] = []any{}
	case "rewriting":
		f["result"], f["improvement"] = "", ""
		f["suggestions"], f["inconsistencies"] = []string{}, []string{}
	case "inconsistency-check":
		f["result"] = ""
	}
	maps.Copy(f, s.sticky)
	maps.Copy(f, s.pending)
	maps.Copy(f, fields)
	if usage, ok := f["tokens"].([]llm.Usage); ok && usage == nil {
		f["tokens"] = []llm.Usage{}
	}
	return f
}
