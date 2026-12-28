package tutor

import (
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

func courseDetailsTool(course api.CourseDTO, simple bool) tool {
	if simple {
		return noArgTool("get_simple_course_details", describeTool("get_simple_course_details"), func() any {
			return map[string]any{
				"course_name": textOr(course.Name, "No course provided"), "course_description": textOr(course.Description, "No course description provided"),
			}
		})
	}
	return noArgTool("get_course_details", describeTool("get_course_details"), func() any {
		return map[string]any{
			"course_name":          textOr(course.Name, "No course name provided"),
			"course_description":   textOr(course.Description, "No course description provided"),
			"programming_language": textOr(course.DefaultProgrammingLanguage, "No programming language provided"),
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

func exerciseType(value api.ExerciseType) string {
	return strings.ReplaceAll(strings.ToUpper(string(value)), "-", "_")
}

func exerciseListTool(exercises []api.ExerciseWithSubmissionsDTO) tool {
	return noArgTool("get_exercise_list", describeTool("get_exercise_list"), func() any {
		now := time.Now()
		results := make([]map[string]any, 0, len(exercises))
		for _, ex := range exercises {
			var dueOver *bool
			if ex.DueDate != nil {
				dueOver = api.Ptr(ex.DueDate.Before(now))
			}
			results = append(results, map[string]any{
				"id": ex.Id, "url": ex.Url, "title": ex.Title, "type": exerciseType(ex.Type), "mode": ex.Mode,
				"max_points": ex.MaxPoints, "bonus_points": ex.BonusPoints, "difficulty_level": ex.DifficultyLevel,
				"release_date": ex.ReleaseDate, "due_date": ex.DueDate, "inclusion_mode": ex.InclusionMode,
				"presentation_score_enabled": ex.PresentationScoreEnabled,
				"submissions":                append([]api.SimpleSubmissionDTO{}, api.Value(ex.Submissions)...), "due_date_over": dueOver,
			})
		}
		return results
	})
}

func lectureListTool(lectures []api.PyrisLectureDTO) tool {
	return noArgTool("get_lecture_list", describeTool("get_lecture_list"), func() any {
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
