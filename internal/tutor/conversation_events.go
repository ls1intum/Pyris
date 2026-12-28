package tutor

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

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

type pointOutParameters struct {
	LectureUnitID   int      `json:"lectureUnitId"`
	Page            *int     `json:"page,omitempty"`
	Timestamp       *float64 `json:"timestamp,omitempty"`
	LectureUnitName string   `json:"lectureUnitName,omitempty"`
	DisplayPage     *int     `json:"displayPage,omitempty"`
}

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
	var p pointOutParameters
	if err := json.Unmarshal(command.Parameters, &p); err != nil || p.LectureUnitID <= 0 ||
		p.Page == nil && p.Timestamp == nil || p.Page != nil && *p.Page < 1 ||
		p.Timestamp != nil && *p.Timestamp < 0 || p.DisplayPage != nil && *p.DisplayPage < 1 {
		return "Earlier in this conversation, Iris pointed the student to a position in the combined view."
	}
	var targets []string
	if p.Page != nil {
		if p.DisplayPage != nil {
			targets = append(targets, fmt.Sprintf("the slide on page %d", *p.DisplayPage))
		} else {
			targets = append(targets, "a slide")
		}
	}
	if p.Timestamp != nil {
		targets = append(targets, fmt.Sprintf("the video at %.0fs", math.RoundToEven(*p.Timestamp)))
	}
	unit := fmt.Sprintf("lecture unit %d", p.LectureUnitID)
	if p.LectureUnitName != "" {
		unit = fmt.Sprintf("lecture unit '%s' (id %d)", p.LectureUnitName, p.LectureUnitID)
	}
	return fmt.Sprintf("Earlier in this conversation, Iris pointed the student to %s of %s in the combined view.",
		strings.Join(targets, " and "), unit)
}
