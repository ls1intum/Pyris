package tutor

import (
	"context"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
)

const hiddenAnswer = "[message hidden - user opted out of AI]"

func (r *run) discussionMaterial(ctx context.Context, courseID int) materialTools {
	scope := r.scope(courseID)
	lectures, faqs := r.materialAvailability(ctx, scope)
	return materialTools{run: r, scope: func() material.Scope { return scope }, allowLecture: lectures, allowFAQ: faqs}
}

func discussionTools(tools []tool, material materialTools, course api.CourseDTO) []tool {
	if material.allowLecture {
		tools = append(tools, material.lectureTool())
	}
	if material.allowFAQ {
		tools = append(tools, material.faqTool())
	}
	return append(tools, courseDetailsTool(course, true))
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
