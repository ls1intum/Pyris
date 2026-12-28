package tutor

import (
	"context"
	"fmt"
	"slices"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type suggestedContext struct {
	Mode     api.IrisChatMode `json:"mode"`
	EntityID int              `json:"entityId"`
}

func (c *chatRun) lectureScope() material.Scope {
	scope := c.scope(c.dto.Course.Id)
	if c.switchTo != nil {
		if c.switchTo.Mode == api.LECTURECHAT {
			scope.LectureID = &c.switchTo.EntityID
		}
	} else if c.dto.Lecture != nil {
		scope.LectureID, scope.LectureUnitID = &c.dto.Lecture.Id, c.dto.LectureUnitId
	}
	return scope
}

func (c *chatRun) effectiveMode() api.IrisChatMode {
	if c.switchTo != nil {
		return c.switchTo.Mode
	}
	return c.dto.ChatMode
}

func (c *chatRun) currentEntityID() *int {
	switch c.dto.ChatMode {
	case api.COURSECHAT:
		return &c.dto.Course.Id
	case api.LECTURECHAT:
		if c.dto.Lecture != nil {
			return &c.dto.Lecture.Id
		}
	case api.PROGRAMMINGEXERCISECHAT:
		if c.dto.ProgrammingExercise != nil {
			return &c.dto.ProgrammingExercise.Id
		}
	case api.TEXTEXERCISECHAT:
		if c.dto.TextExercise != nil {
			return &c.dto.TextExercise.Id
		}
	}
	return nil
}

func (c *chatRun) contextSwitchTool() tool {
	const name = "switch_chat_context"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{{name: "mode", kind: "string"}, {name: "entity_id", kind: "integer"}},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			mode := api.IrisChatMode(args.text("mode"))
			id := args.integer("entity_id")
			switch mode {
			case api.COURSECHAT:
				id = c.dto.Course.Id
			case api.PROGRAMMINGEXERCISECHAT, api.TEXTEXERCISECHAT:
				exercise, ok := c.exercise(id)
				if !ok {
					return fmt.Sprintf("Error: no exercise with ID %d exists in this course. Use the exercise list tool to find the correct exercise ID.", id), nil
				}
				mode = exerciseChatMode(exercise)
				if mode == "" {
					return fmt.Sprintf("Error: exercise '%s' has type '%s'. Only programming and text exercises support context switching.", exercise.Title, exercise.Type), nil
				}
			case api.LECTURECHAT:
				lectures := api.Value(c.dto.Course.Lectures)
				if len(lectures) != 0 && !slices.ContainsFunc(lectures, func(lecture api.PyrisLectureDTO) bool { return lecture.Id == id }) {
					return fmt.Sprintf("Error: no lecture with ID %d exists in this course. Use the lecture list tool to find the correct lecture ID.", id), nil
				}
			default:
				return fmt.Sprintf("Error: unknown mode '%s'. Valid modes are: COURSE_CHAT, LECTURE_CHAT, PROGRAMMING_EXERCISE_CHAT, TEXT_EXERCISE_CHAT.", mode), nil
			}
			if active := c.currentEntityID(); c.dto.ChatMode == mode && active != nil && *active == id {
				if c.switchTo != nil {
					c.switchTo = nil
					c.material.clear()
				}
				return "This context is already active. Answer the student's question without switching.", nil
			}
			target := suggestedContext{Mode: mode, EntityID: id}
			if c.switchTo == nil || *c.switchTo != target {
				c.switchTo = &target
				c.material.clear()
			}
			return fmt.Sprintf("Successfully registered the switch to context '%s' with ID %d. It is applied together with your final answer. Now answer the student's question in the new context.", mode, id), nil
		},
	}
}
