package artemistools

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

func CourseDetails(course api.CourseDTO, isShort bool) agent.Tool {
	if isShort {
		return agent.ToolWithoutArguments("get_simple_course_details", prompts.ToolDescription("get_simple_course_details"), func() any {
			return map[string]any{
				"course_name": api.TextOr(course.Name, "No course provided"), "course_description": api.TextOr(course.Description, "No course description provided"),
			}
		})
	}
	return agent.ToolWithoutArguments("get_course_details", prompts.ToolDescription("get_course_details"), func() any {
		return map[string]any{
			"course_name":          api.TextOr(course.Name, "No course name provided"),
			"course_description":   api.TextOr(course.Description, "No course description provided"),
			"programming_language": api.TextOr(course.DefaultProgrammingLanguage, "No programming language provided"),
			"course_start_date":    formatDate(course.StartTime),
			"course_end_date":      formatDate(course.EndTime),
		}
	})
}

func formatDate(date *time.Time) string {
	if date == nil {
		return "No date provided"
	}
	return date.Format("2006-01-02 15:04:05")
}

func NormalizeExerciseType(exerciseType api.ExerciseType) string {
	return strings.ReplaceAll(strings.ToUpper(string(exerciseType)), "-", "_")
}

func ExerciseList(exercises []api.ExerciseWithSubmissionsDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_exercise_list", prompts.ToolDescription("get_exercise_list"), func() any {
		now := time.Now()
		list := make([]map[string]any, 0, len(exercises))
		for _, exercise := range exercises {
			var dueOver *bool
			if exercise.DueDate != nil {
				dueOver = api.Ptr(exercise.DueDate.Before(now))
			}
			list = append(list, map[string]any{
				"id": exercise.Id, "url": exercise.Url, "title": exercise.Title, "type": NormalizeExerciseType(exercise.Type), "mode": exercise.Mode,
				"max_points": exercise.MaxPoints, "bonus_points": exercise.BonusPoints, "difficulty_level": exercise.DifficultyLevel,
				"release_date": exercise.ReleaseDate, "due_date": exercise.DueDate, "inclusion_mode": exercise.InclusionMode,
				"presentation_score_enabled": exercise.PresentationScoreEnabled,
				"submissions":                append([]api.SimpleSubmissionDTO{}, api.Value(exercise.Submissions)...), "due_date_over": dueOver,
			})
		}
		return list
	})
}

func LectureList(lectures []api.PyrisLectureDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_lecture_list", prompts.ToolDescription("get_lecture_list"), func() any {
		list := make([]map[string]any, 0, len(lectures))
		for _, lecture := range lectures {
			names := make([]*string, 0, len(api.Value(lecture.Units)))
			for _, unit := range api.Value(lecture.Units) {
				names = append(names, unit.Name)
			}
			list = append(list, map[string]any{
				"lecture_id": lecture.Id, "lecture_name": lecture.Title, "lecture_unit_names": names,
			})
		}
		return list
	})
}
