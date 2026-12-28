package struggle

import (
	"encoding/json"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

func parseConfirmClose(raw string) callback.Fields {
	obj := modeltext.OuterObject(raw)
	rationale := nonBlankJSON(obj["rationale"])
	fields := callback.Fields{"resolved": false, "closing_sentence": nil, "episode_label": nil, "rationale": rationale}
	if validGateAction(api.Value(nonBlankJSON(obj["action"]))) {
		fields["rationale"] = markRationale("refused close: answer carried a gate action", rationale)
		return fields
	}
	var resolved bool
	if err := json.Unmarshal(obj["resolved"], &resolved); err != nil || !resolved {
		return fields
	}
	fields["resolved"] = true
	sentence := nonBlankJSON(obj["closingSentence"])
	label := nonBlankJSON(obj["episodeLabel"])
	if sentence == nil || label == nil {
		fields["rationale"] = markRationale("degraded close: model omitted closingSentence/episodeLabel", rationale)
	}
	if sentence == nil {
		sentence = api.Ptr("Nice work, that looks resolved.")
	}
	if label == nil {
		label = api.Ptr("Resolved")
	}
	fields["closing_sentence"], fields["episode_label"] = sentence, label
	return fields
}

func markRationale(marker string, rationale *string) *string {
	if rationale != nil {
		marker += " (" + *rationale + ")"
	}
	return &marker
}
