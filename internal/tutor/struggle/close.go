package struggle

// This file reads the answer to the question whether a problem is solved.

import (
	"encoding/json"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

// closeFields returns the fields of the callback for the answer in text. The
// problem counts as solved only if the model says so clearly.
//
// If the texts for the student are missing, general ones are used, and
// rationale says so. Leaving the problem open would be wrong, because the
// decision itself was made.
func closeFields(text string) callback.Fields {
	answer := modeltext.OuterObject(text)
	rationale := nonBlankText(answer["rationale"])
	fields := callback.Fields{"resolved": false, "closing_sentence": nil, "episode_label": nil, "rationale": rationale}
	// The model has answered another question than the one that was asked.
	if isValidAction(api.Value(nonBlankText(answer["action"]))) {
		fields["rationale"] = markRationale("refused close: answer carried a gate action", rationale)
		return fields
	}
	var resolved bool
	if err := json.Unmarshal(answer["resolved"], &resolved); err != nil || !resolved {
		return fields
	}
	fields["resolved"] = true
	sentence := nonBlankText(answer["closingSentence"])
	label := nonBlankText(answer["episodeLabel"])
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

// markRationale adds a marker to the reason of the model. It is written to a
// log in Artemis.
func markRationale(marker string, rationale *string) *string {
	if rationale != nil {
		marker += " (" + *rationale + ")"
	}
	return &marker
}
