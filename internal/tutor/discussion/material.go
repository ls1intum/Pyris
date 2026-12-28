package discussion

import (
	"context"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/artemistools"
	"github.com/ls1intum/Pyris/internal/tutor/materialtools"
)

const hiddenAnswer = "[message hidden - user opted out of AI]"

func discussionMaterial(ctx context.Context, r *agent.Run, courseID int) materialtools.SearchTools {
	scope := r.CourseScope(courseID)
	lectures, faqs := materialtools.Available(ctx, r, scope)
	return materialtools.SearchTools{Run: r, Scope: func() material.Scope { return scope }, HasLectures: lectures, HasFAQs: faqs}
}

func discussionTools(tools []agent.Tool, material materialtools.SearchTools, course api.CourseDTO) []agent.Tool {
	if material.HasLectures {
		tools = append(tools, material.LectureSearch())
	}
	if material.HasFAQs {
		tools = append(tools, material.FAQSearch())
	}
	return append(tools, artemistools.CourseDetails(course, true))
}

func currentDateNote() string {
	return "Current Date: " + time.Now().UTC().Format("2006-01-02 15:04:05")
}

func discussionAnswer(answer api.AnswerPostDTO) string {
	if api.Value(answer.Redacted) {
		return hiddenAnswer
	}
	return api.Value(answer.Content)
}
