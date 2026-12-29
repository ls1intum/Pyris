package discussion

// This file contains what both pipelines share.

import (
	"context"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/materialtools"
)

// hiddenAnswerNotice takes the place of an answer that a model may not read.
const hiddenAnswerNotice = "[message hidden - user opted out of AI]"

// searchToolsFor returns the searches in a course without citations. It finds
// out first whether the course has any content.
func searchToolsFor(ctx context.Context, run *agent.Run, courseID int) materialtools.SearchTools {
	scope := run.CourseScope(courseID)
	hasLectures, hasFAQs := materialtools.CheckAvailability(ctx, run, scope)
	return materialtools.SearchTools{Run: run, Scope: func() material.Scope { return scope }, HasLectures: hasLectures, HasFAQs: hasFAQs}
}

// withCommonTools adds the available searches and the details of the course to
// tools.
func withCommonTools(tools []agent.Tool, searchTools materialtools.SearchTools, course api.CourseDTO) []agent.Tool {
	if searchTools.HasLectures {
		tools = append(tools, searchTools.LectureSearch())
	}
	if searchTools.HasFAQs {
		tools = append(tools, searchTools.FAQSearch())
	}
	return append(tools, artemistools.CourseDetails(course, true))
}

// currentDateNote tells the model the date, which it needs for questions about
// deadlines.
func currentDateNote() string {
	return "Current Date: " + time.Now().UTC().Format("2006-01-02 15:04:05")
}

// visibleAnswerText returns the text of an answer, or the notice if its author
// has opted out of AI.
func visibleAnswerText(answer api.AnswerPostDTO) string {
	if api.Value(answer.Redacted) {
		return hiddenAnswerNotice
	}
	return api.Value(answer.Content)
}
