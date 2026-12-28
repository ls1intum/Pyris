package conversation

// This file describes what has happened in a conversation apart from messages.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// describeContextSwitch says that the student has chosen another exercise or
// lecture.
func describeContextSwitch(raw json.RawMessage) string {
	var marker struct {
		Transition string `json:"transition"`
		EntityID   *int   `json:"entityId"`
		Name       string `json:"name"`
	}
	_ = json.Unmarshal(raw, &marker)
	id := "None"
	if marker.EntityID != nil {
		id = fmt.Sprint(*marker.EntityID)
	}
	switch marker.Transition {
	case "added":
		return fmt.Sprintf("[context_switch] The student added the context '%s' with ID '%s' to the chat.", marker.Name, id)
	case "removed":
		return "[context_switch] The student removed the active context and returned to the course-level chat."
	case "changed":
		return fmt.Sprintf("[context_switch] The student switched the chat context to '%s' with ID '%s'.", marker.Name, id)
	default:
		return fmt.Sprintf("[context_switch] The student changed the chat context to '%s' with ID '%s'.", marker.Name, id)
	}
}

// PointOut moves the student to a slide, to a moment in the video, or to both.
// It is sent as a command and is stored in the conversation afterwards.
type PointOut struct {
	LectureUnitID int `json:"lectureUnitId"`
	// Page is the position of the slide in the PDF, starting at 1.
	Page *int `json:"page,omitempty"`
	// Timestamp is in seconds.
	Timestamp *float64 `json:"timestamp,omitempty"`
	// LectureUnitName is added by Artemis when it stores the command.
	LectureUnitName string `json:"lectureUnitName,omitempty"`
	// DisplayPage is the number printed on the slide. It is only shown to
	// people.
	DisplayPage *int `json:"displayPage,omitempty"`
}

// describeCommand says what Iris has done in the browser of the student. The
// position in the PDF is not mentioned, because the model could repeat it to
// the student, who sees the printed number.
//
// The sentence is in the past and says nothing about the present position. It
// never fails: a damaged command gets a general sentence.
func describeCommand(raw json.RawMessage) string {
	var command struct {
		Type       string          `json:"type"`
		Parameters json.RawMessage `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &command); err != nil || command.Type == "" || len(command.Parameters) == 0 {
		return "Iris performed an action in the student's view earlier in this conversation."
	}
	if command.Type != "pointOut" {
		return fmt.Sprintf("Iris performed a '%s' action in the student's view earlier in this conversation.", command.Type)
	}
	var target PointOut
	if err := json.Unmarshal(command.Parameters, &target); err != nil || target.LectureUnitID <= 0 ||
		target.Page == nil && target.Timestamp == nil || target.Page != nil && *target.Page < 1 ||
		target.Timestamp != nil && *target.Timestamp < 0 || target.DisplayPage != nil && *target.DisplayPage < 1 {
		return "Earlier in this conversation, Iris pointed the student to a position in the combined view."
	}
	var targets []string
	if target.Page != nil {
		if target.DisplayPage != nil {
			targets = append(targets, fmt.Sprintf("the slide on page %d", *target.DisplayPage))
		} else {
			targets = append(targets, "a slide")
		}
	}
	if target.Timestamp != nil {
		targets = append(targets, fmt.Sprintf("the video at %.0fs", math.RoundToEven(*target.Timestamp)))
	}
	unit := fmt.Sprintf("lecture unit %d", target.LectureUnitID)
	if target.LectureUnitName != "" {
		unit = fmt.Sprintf("lecture unit '%s' (id %d)", target.LectureUnitName, target.LectureUnitID)
	}
	return fmt.Sprintf("Earlier in this conversation, Iris pointed the student to %s of %s in the combined view.",
		strings.Join(targets, " and "), unit)
}
