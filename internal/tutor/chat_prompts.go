package tutor

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

func (c *chatRun) exerciseDetails() (id int, title, statement, language string, start, end *time.Time) {
	switch {
	case c.dto.ProgrammingExercise != nil:
		e := c.dto.ProgrammingExercise
		return e.Id, api.Value(e.Title), api.Value(e.ProblemStatement), strings.ToLower(api.Value(e.ProgrammingLanguage)),
			e.StartDate, e.EndDate
	case c.dto.TextExercise != nil:
		e := c.dto.TextExercise
		return e.Id, api.Value(e.Title), api.Value(e.ProblemStatement), "", e.StartDate, e.EndDate
	default:
		return
	}
}

func supportLevel(settings api.PipelineExecutionSettingsDTO) string {
	level := string(api.Value(settings.SupportLevel))
	if level == "" {
		return "moderate"
	}
	return level
}

func (c *chatRun) systemPrompt() string {
	id, title, statement, language, start, end := c.exerciseDetails()
	return renderPrompt("chat_system_prompt", promptData{
		"chat_mode": c.dto.ChatMode, "support_level": supportLevel(c.settings), "user_language": api.Value(c.dto.User.LangKey),
		"custom_instructions": customInstructions(api.Value(c.dto.CustomInstructions)), "course_name": api.Value(c.dto.Course.Name),
		"allow_lecture_tool": c.material.allowLecture, "allow_faq_tool": c.material.allowFAQ, "has_exercises": len(api.Value(c.dto.Course.Exercises)) != 0,
		"lecture_name": api.Value(api.Value(c.dto.Lecture).Title), "can_point_out_in_combined_view": c.material.allowLecture && c.view.combinedUnit > 0,
		"exercise_title": title, "problem_statement": statement, "programming_language": language, "exercise_id": id,
		"start_date": pythonDateTime(start), "end_date": pythonDateTime(end), "local_model": c.local(),
	})
}

func (c *chatRun) turnPrompt(event string, positions []string) string {
	id, _, _, language, _, _ := c.exerciseDetails()
	return renderPrompt("chat_turn_context", promptData{
		"chat_mode": c.dto.ChatMode, "current_date": time.Now().UTC().Format("2006-01-02 15:04:05"),
		"current_view_blocks": positions, "current_view_is_combined": c.view.combined != nil,
		"allow_lecture_tool": c.material.allowLecture, "exercise_id": id,
		"text_exercise_submission": api.Value(c.dto.TextExerciseSubmission), "programming_language": language,
		"event": event,
	})
}
