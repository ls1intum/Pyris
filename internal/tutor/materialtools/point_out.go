package materialtools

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

func (v *LectureView) PointOut(material *SearchTools) agent.Tool {
	const name = "point_out_relevant_lecture_position"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{
			{Name: "page", Kind: "integer", Optional: true}, {Name: "timestamp", Kind: "number", Optional: true},
		},
		Invoke: func(_ context.Context, args agent.Arguments) (any, error) {
			return v.pointOut(material, args.OptionalInteger("page"), args.OptionalNumber("timestamp")), nil
		},
	}
}

func segmentContains(p material.Passage, timestamp float64) bool {
	return p.SegmentStartTime <= timestamp && timestamp < p.SegmentEndTime
}

func (v *LectureView) pointOut(tools *SearchTools, page *int, timestamp *float64) string {
	switch {
	case v.moved:
		return "You already moved the student's view in this answer, and only one point-out per answer is allowed. Describe any further positions in your text instead."
	case page == nil && timestamp == nil:
		return "Nothing to point to. Pass a slide page and/or a video timestamp taken from the retrieved lecture results."
	case tools.searches == 0:
		return "No lecture content has been retrieved yet, so there is nothing to point to. Call the lecture content retrieval tool first, then point the student to a page or timestamp from its results."
	}
	params := conversation.PointOut{LectureUnitID: v.CombinedUnitID}
	var problems []string
	if page != nil {
		passage, found := findPointOutPage(tools.Found, v.CombinedUnitID, *page)
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("slide page %d is not among the retrieved results for the lecture unit the student is viewing", *page))
		case v.Combined.Slides == nil || v.Combined.Slides.Page != *page:
			params.Page = page
			if printed := passage.DisplayPageNumber; printed != nil && *printed > 0 {
				params.DisplayPage = printed
			}
		}
	}
	if timestamp != nil {
		found := slices.ContainsFunc(tools.Found.Transcriptions, func(segment material.Passage) bool {
			return segment.LectureUnitID == v.CombinedUnitID && segmentContains(segment, *timestamp)
		})
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("the video timestamp %gs does not fall within any retrieved video segment of the lecture unit the student is viewing", *timestamp))
		case v.Combined.Video == nil || math.Abs(v.Combined.Video.Timestamp-*timestamp) > 0.5:
			params.Timestamp = timestamp
		}
	}
	if len(problems) != 0 {
		reason := strings.Join(problems, " and ")
		return strings.ToUpper(reason[:1]) + reason[1:] + ", so the student's view was not moved. Point only to a page or timestamp that appears in the retrieved results."
	}
	if params.Page == nil && params.Timestamp == nil {
		return "The student is already looking at that position, so their view was not moved. Refer to it naturally in your answer."
	}
	applied, err := tools.Run.Reporter.Command(callback.Fields{"type": "pointOut", "parameters": params})
	if err != nil || !applied {
		return "The student's view could not be moved (they may have left the combined view). Do not tell the student you moved their view."
	}
	v.moved = true
	var shown []string
	if params.Page != nil {
		shown = append(shown, "the requested slide page")
	}
	if params.Timestamp != nil {
		shown = append(shown, fmt.Sprintf("the video at %.0f seconds", *params.Timestamp))
	}
	return "You brought up " + strings.Join(shown, " and ") + " on the student's screen. This is what the student sees now, " +
		"so any earlier description of their current position is out of date. Refer to what " +
		"you just opened naturally in your answer (e.g. \"as you can see on the slide I just opened ...\")."
}

func findPointOutPage(content material.LectureContent, unit, page int) (material.Passage, bool) {
	for _, passages := range [][]material.Passage{content.PageChunks, content.Segments} {
		for _, passage := range passages {
			if passage.LectureUnitID == unit && passage.PageNumber != nil && *passage.PageNumber == page {
				return passage, true
			}
		}
	}
	return material.Passage{}, false
}
