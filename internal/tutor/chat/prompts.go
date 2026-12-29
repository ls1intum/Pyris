package chat

// This file collects the values for the prompts.

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// exerciseDetails returns the values of the exercise in the request. All are
// empty in a chat without one. language is the programming language in lower
// case.
func (c *chatRun) exerciseDetails() (id int, title, statement, language string, start, end *time.Time) {
	switch {
	case c.request.ProgrammingExercise != nil:
		exercise := c.request.ProgrammingExercise
		return exercise.Id, api.Value(exercise.Title), api.Value(exercise.ProblemStatement), strings.ToLower(api.Value(exercise.ProgrammingLanguage)),
			exercise.StartDate, exercise.EndDate
	case c.request.TextExercise != nil:
		exercise := c.request.TextExercise
		return exercise.Id, api.Value(exercise.Title), api.Value(exercise.ProblemStatement), "", exercise.StartDate, exercise.EndDate
	default:
		return
	}
}

// supportLevel returns how much help the student may get: "low", "moderate" or
// "high".
func supportLevel(settings api.PipelineExecutionSettingsDTO) string {
	level := string(api.Value(settings.SupportLevel))
	if level == "" {
		return "moderate"
	}
	return level
}

// systemPrompt returns the first message. It contains only what stays the same
// during a conversation, because a provider can then reuse it. Everything else
// belongs in [chatRun.turnPrompt].
func (c *chatRun) systemPrompt() string {
	id, title, statement, language, start, end := c.exerciseDetails()
	return prompts.Render("chat_system_prompt", prompts.Data{
		"chat_mode": c.request.ChatMode, "support_level": supportLevel(c.Settings), "user_language": api.Value(c.request.User.LangKey),
		"custom_instructions": prompts.CustomInstructions(api.Value(c.request.CustomInstructions)), "course_name": api.Value(c.request.Course.Name),
		"allow_lecture_tool": c.material.HasLectures, "allow_faq_tool": c.material.HasFAQs, "has_exercises": len(api.Value(c.request.Course.Exercises)) != 0,
		"lecture_name": api.Value(api.Value(c.request.Lecture).Title), "can_point_out_in_combined_view": c.material.HasLectures && c.view.CombinedUnitID > 0,
		"exercise_title": title, "problem_statement": statement, "programming_language": language, "exercise_id": id,
		"start_date": pythontext.DateTime(start), "end_date": pythontext.DateTime(end), "local_model": c.IsLocal(),
	})
}

// turnPrompt returns the last message with everything that can be different
// next time: the date, the position in the lecture, the text of the student,
// and the event.
func (c *chatRun) turnPrompt(event string, positions []string) string {
	id, _, _, language, _, _ := c.exerciseDetails()
	return prompts.Render("chat_turn_context", prompts.Data{
		"chat_mode": c.request.ChatMode, "current_date": time.Now().UTC().Format("2006-01-02 15:04:05"),
		"current_view_blocks": positions, "current_view_is_combined": c.view.Combined != nil,
		"allow_lecture_tool": c.material.HasLectures, "exercise_id": id,
		"text_exercise_submission": api.Value(c.request.TextExerciseSubmission), "programming_language": language,
		"event": event,
	})
}
