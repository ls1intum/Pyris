package materialtools

// This file moves the view of the student to another position.

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// PointOut returns the tool that opens a slide, a moment of the video, or both.
// searchTools contains the results of the searches so far.
func (v *LectureView) PointOut(searchTools *SearchTools) agent.Tool {
	const name = "point_out_relevant_lecture_position"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{
			{Name: "page", Type: "integer", Optional: true}, {Name: "timestamp", Type: "number", Optional: true},
		},
		Invoke: func(_ context.Context, arguments agent.Arguments) (any, error) {
			return v.moveView(searchTools, arguments.OptionalInteger("page"), arguments.OptionalNumber("timestamp")), nil
		},
	}
}

// segmentContains reports whether a moment belongs to a part of the transcript.
// The end belongs to the next part.
func segmentContains(segment material.Passage, timestamp float64) bool {
	return segment.SegmentStartTime <= timestamp && timestamp < segment.SegmentEndTime
}

// moveView checks the target, sends it to Artemis, waits until the browser has
// moved, and returns what the model may tell the student. page is the position
// in the PDF, not the printed number.
//
// One answer can move the student once. A failed attempt does not count.
func (v *LectureView) moveView(searchTools *SearchTools, page *int, timestamp *float64) string {
	switch {
	case v.wasMoved:
		return "You already moved the student's view in this answer, and only one point-out per answer is allowed. Describe any further positions in your text instead."
	case page == nil && timestamp == nil:
		return "Nothing to point to. Pass a slide page and/or a video timestamp taken from the retrieved lecture results."
	case searchTools.searchCount == 0:
		return "No lecture content has been retrieved yet, so there is nothing to point to. Call the lecture content retrieval tool first, then point the student to a page or timestamp from its results."
	}
	target := conversation.PointOut{LectureUnitID: v.CombinedUnitID}
	// Both parts are checked before the answer, so the model can correct both
	// at once.
	var problems []string
	if page != nil {
		passage, found := findRetrievedPage(searchTools.Found, v.CombinedUnitID, *page)
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("slide page %d is not among the retrieved results for the lecture unit the student is viewing", *page))
		case v.Combined.Slides == nil || v.Combined.Slides.Page != *page:
			target.Page = page
			if printed := passage.DisplayPageNumber; printed != nil && *printed > 0 {
				target.DisplayPage = printed
			}
		}
	}
	if timestamp != nil {
		found := slices.ContainsFunc(searchTools.Found.Transcriptions, func(segment material.Passage) bool {
			return segment.LectureUnitID == v.CombinedUnitID && segmentContains(segment, *timestamp)
		})
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("the video timestamp %gs does not fall within any retrieved video segment of the lecture unit the student is viewing", *timestamp))
		// Half a second is not visible as a difference.
		case v.Combined.Video == nil || math.Abs(v.Combined.Video.Timestamp-*timestamp) > 0.5:
			target.Timestamp = timestamp
		}
	}
	if len(problems) != 0 {
		reason := strings.Join(problems, " and ")
		return strings.ToUpper(reason[:1]) + reason[1:] + ", so the student's view was not moved. Point only to a page or timestamp that appears in the retrieved results."
	}
	if target.Page == nil && target.Timestamp == nil {
		return "The student is already looking at that position, so their view was not moved. Refer to it naturally in your answer."
	}
	applied, err := searchTools.Run.Reporter.SendCommand(callback.Fields{"type": "pointOut", "parameters": target})
	if err != nil || !applied {
		return "The student's view could not be moved (they may have left the combined view). Do not tell the student you moved their view."
	}
	v.wasMoved = true
	var shown []string
	if target.Page != nil {
		shown = append(shown, "the requested slide page")
	}
	if target.Timestamp != nil {
		shown = append(shown, fmt.Sprintf("the video at %.0f seconds", *target.Timestamp))
	}
	return "You brought up " + strings.Join(shown, " and ") + " on the student's screen. This is what the student sees now, " +
		"so any earlier description of their current position is out of date. Refer to what " +
		"you just opened naturally in your answer (e.g. \"as you can see on the slide I just opened ...\")."
}

// findRetrievedPage returns the passage of a slide from the results of the
// searches. Transcripts are left out, because their page is the printed number.
func findRetrievedPage(content material.LectureContent, unitID, page int) (material.Passage, bool) {
	for _, passages := range [][]material.Passage{content.PageChunks, content.Segments} {
		for _, passage := range passages {
			if passage.LectureUnitID == unitID && passage.PageNumber != nil && *passage.PageNumber == page {
				return passage, true
			}
		}
	}
	return material.Passage{}, false
}
