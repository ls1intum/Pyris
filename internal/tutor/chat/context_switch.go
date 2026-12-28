package chat

// This file lets the model change what the chat is about.
//
// A student can ask about another exercise than the open one. The model then
// registers a switch. It is valid for the rest of the answer, and Artemis
// applies it when it receives the answer. The data of the new exercise is
// available from the next message on.

import (
	"context"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// suggestedContext is the target of a switch as Artemis reads it.
type suggestedContext struct {
	Mode     api.IrisChatMode `json:"mode"`
	EntityID int              `json:"entityId"`
}

// lectureScope returns where to search for lectures at this moment.
func (c *chatRun) lectureScope() material.Scope {
	scope := c.CourseScope(c.request.Course.Id)
	if c.switchTo != nil {
		if c.switchTo.Mode == api.LECTURECHAT {
			scope.LectureID = &c.switchTo.EntityID
		}
	} else if c.request.Lecture != nil {
		scope.LectureID, scope.LectureUnitID = &c.request.Lecture.Id, c.request.LectureUnitId
	}
	return scope
}

// activeMode returns the kind of chat after a switch.
func (c *chatRun) activeMode() api.IrisChatMode {
	if c.switchTo != nil {
		return c.switchTo.Mode
	}
	return c.request.ChatMode
}

// originalEntityID returns the ID of the course, the lecture or the exercise in
// the request, or nil if it is missing.
func (c *chatRun) originalEntityID() *int {
	switch c.request.ChatMode {
	case api.COURSECHAT:
		return &c.request.Course.Id
	case api.LECTURECHAT:
		if c.request.Lecture != nil {
			return &c.request.Lecture.Id
		}
	case api.PROGRAMMINGEXERCISECHAT:
		if c.request.ProgrammingExercise != nil {
			return &c.request.ProgrammingExercise.Id
		}
	case api.TEXTEXERCISECHAT:
		if c.request.TextExercise != nil {
			return &c.request.TextExercise.Id
		}
	}
	return nil
}

// contextSwitchTool returns the tool that registers a switch. It checks that
// the target exists in the course. A switch back to the original context
// removes the earlier one.
func (c *chatRun) contextSwitchTool() agent.Tool {
	const name = "switch_chat_context"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{{Name: "mode", Type: "string"}, {Name: "entity_id", Type: "integer"}},
		Invoke: func(_ context.Context, arguments agent.Arguments) (any, error) {
			mode := api.IrisChatMode(arguments.Text("mode"))
			id := arguments.Integer("entity_id")
			switch mode {
			case api.COURSECHAT:
				id = c.request.Course.Id
			case api.PROGRAMMINGEXERCISECHAT, api.TEXTEXERCISECHAT:
				exercise, ok := c.findExercise(id)
				if !ok {
					return fmt.Sprintf("Error: no exercise with ID %d exists in this course. Use the exercise list tool to find the correct exercise ID.", id), nil
				}
				// The type of the exercise decides, not the mode that the model
				// has named.
				mode = exerciseChatMode(exercise)
				if mode == "" {
					return fmt.Sprintf("Error: exercise '%s' has type '%s'. Only programming and text exercises support context switching.", exercise.Title, exercise.Type), nil
				}
			case api.LECTURECHAT:
				lectures := api.Value(c.request.Course.Lectures)
				if len(lectures) != 0 && !slices.ContainsFunc(lectures, func(lecture api.PyrisLectureDTO) bool { return lecture.Id == id }) {
					return fmt.Sprintf("Error: no lecture with ID %d exists in this course. Use the lecture list tool to find the correct lecture ID.", id), nil
				}
			default:
				return fmt.Sprintf("Error: unknown mode '%s'. Valid modes are: COURSE_CHAT, LECTURE_CHAT, PROGRAMMING_EXERCISE_CHAT, TEXT_EXERCISE_CHAT.", mode), nil
			}
			if originalID := c.originalEntityID(); c.request.ChatMode == mode && originalID != nil && *originalID == id {
				if c.switchTo != nil {
					c.switchTo = nil
					c.material.Reset()
				}
				return "This context is already active. Answer the student's question without switching.", nil
			}
			target := suggestedContext{Mode: mode, EntityID: id}
			if c.switchTo == nil || *c.switchTo != target {
				c.switchTo = &target
				c.material.Reset()
			}
			return fmt.Sprintf("Successfully registered the switch to context '%s' with ID %d. It is applied together with your final answer. Now answer the student's question in the new context.", mode, id), nil
		},
	}
}
