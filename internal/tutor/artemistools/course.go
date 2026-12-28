package artemistools

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

func CourseDetails(course api.CourseDTO, simple bool) agent.Tool {
	if simple {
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
			"course_start_date":    fmtDate(course.StartTime),
			"course_end_date":      fmtDate(course.EndTime),
		}
	})
}

func fmtDate(date *time.Time) string {
	if date == nil {
		return "No date provided"
	}
	return date.Format("2006-01-02 15:04:05")
}

func ExerciseType(value api.ExerciseType) string {
	return strings.ReplaceAll(strings.ToUpper(string(value)), "-", "_")
}

func ExerciseList(exercises []api.ExerciseWithSubmissionsDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_exercise_list", prompts.ToolDescription("get_exercise_list"), func() any {
		now := time.Now()
		results := make([]map[string]any, 0, len(exercises))
		for _, ex := range exercises {
			var dueOver *bool
			if ex.DueDate != nil {
				dueOver = api.Ptr(ex.DueDate.Before(now))
			}
			results = append(results, map[string]any{
				"id": ex.Id, "url": ex.Url, "title": ex.Title, "type": ExerciseType(ex.Type), "mode": ex.Mode,
				"max_points": ex.MaxPoints, "bonus_points": ex.BonusPoints, "difficulty_level": ex.DifficultyLevel,
				"release_date": ex.ReleaseDate, "due_date": ex.DueDate, "inclusion_mode": ex.InclusionMode,
				"presentation_score_enabled": ex.PresentationScoreEnabled,
				"submissions":                append([]api.SimpleSubmissionDTO{}, api.Value(ex.Submissions)...), "due_date_over": dueOver,
			})
		}
		return results
	})
}

func LectureList(lectures []api.PyrisLectureDTO) agent.Tool {
	return agent.ToolWithoutArguments("get_lecture_list", prompts.ToolDescription("get_lecture_list"), func() any {
		results := make([]map[string]any, 0, len(lectures))
		for _, lecture := range lectures {
			names := make([]*string, 0, len(api.Value(lecture.Units)))
			for _, unit := range api.Value(lecture.Units) {
				names = append(names, unit.Name)
			}
			results = append(results, map[string]any{
				"lecture_id": lecture.Id, "lecture_name": lecture.Title, "lecture_unit_names": names,
			})
		}
		return results
	})
}
