package tutor

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

//go:embed prompts/tool-descriptions.json
var toolDescriptionJSON []byte

var toolDescriptions = func() map[string]string {
	var descriptions map[string]string
	if err := json.Unmarshal(toolDescriptionJSON, &descriptions); err != nil {
		panic(err)
	}
	return descriptions
}()

func describeTool(name string) string {
	if description := toolDescriptions[name]; description != "" {
		return description
	}
	panic("missing description for " + name)
}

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

func textOr(text *string, fallback string) string {
	if text != nil && *text != "" {
		return *text
	}
	return fallback
}

func pythonValue[T any](value *T) string {
	if value == nil {
		return "None"
	}
	return fmt.Sprint(*value)
}

func fmtDate(date *time.Time) string {
	if date == nil {
		return "No date provided"
	}
	return date.Format("2006-01-02 15:04:05")
}

func pythonDateTime(date *time.Time) string {
	if date == nil {
		return ""
	}
	layout := "2006-01-02 15:04:05-07:00"
	if date.Nanosecond() != 0 {
		layout = "2006-01-02 15:04:05.000000-07:00"
	}
	return date.Format(layout)
}

func isoDateTime(date *time.Time, fallback string) string {
	if date == nil {
		return fallback
	}
	return strings.Replace(pythonDateTime(api.Ptr(date.UTC())), " ", "T", 1)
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

func exerciseDetailsTool(start, end *time.Time) tool {
	return noArgTool("get_additional_exercise_details", describeTool("get_additional_exercise_details"), func() any {
		var dueOver *bool
		if end != nil {
			dueOver = api.Ptr(end.Before(time.Now()))
		}
		return map[string]any{
			"start_date":    isoDateTime(start, "No start date provided"),
			"end_date":      isoDateTime(end, "No end date provided"),
			"due_date_over": dueOver,
		}
	})
}

func problemStatementTool(statement *string) tool {
	return noArgTool("get_problem_statement", describeTool("get_problem_statement"), func() any {
		return textOr(statement, "No problem statement provided")
	})
}

func exampleSolutionTool(exercise *api.TextExerciseDTO) tool {
	return noArgTool("get_example_solution", describeTool("get_example_solution"), func() any {
		return textOr(exercise.ExampleSolution, "No example solution provided")
	})
}

func lastArtifactTool(history []api.PyrisMessage) tool {
	return noArgTool("get_last_artifact", describeTool("get_last_artifact"), func() any {
		for i := len(history) - 1; i >= 0; i-- {
			if message := history[i]; message.Sender == api.ARTIFACT {
				if text := firstContent(message).Text; text != nil {
					return *text
				}
				return "Artifact message has no content."
			}
		}
		return "No artifact found in chat history."
	})
}

func pythonBool(value bool) string {
	if value {
		return "True"
	}
	return "False"
}

func submissionDetailsTool(submission *api.ProgrammingSubmissionDTO) tool {
	return noArgTool("get_submission_details", describeTool("get_submission_details"), func() any {
		result := map[string]string{
			"submission_date": "No submission date is provided", "is_practice": "No is practice is provided",
			"build_failed": "No build failed is provided", "latest_result": "No latest result is provided",
		}
		if submission == nil {
			return result
		}
		if date := pythonDateTime(submission.Date); date != "" {
			result["submission_date"] = date
		}
		result["is_practice"] = pythonBool(submission.IsPractice)
		result["build_failed"] = pythonBool(submission.BuildFailed)
		if latest := submission.LatestResult; latest != nil {
			result["latest_result"] = jsonText(latest)
		}
		return result
	})
}

func feedbackTool(submission *api.ProgrammingSubmissionDTO) tool {
	return noArgTool("get_feedbacks", describeTool("get_feedbacks"), func() any {
		if submission == nil || submission.LatestResult == nil {
			return "No feedbacks available."
		}
		feedback := api.Value(submission.LatestResult.Feedbacks)
		if len(feedback) == 0 {
			return "No feedbacks."
		}
		lines := make([]string, len(feedback))
		for i, item := range feedback {
			var outcome string
			switch {
			case item.HasTestCase == nil:
				// Old Artemis versions did not report whether this was a test.
			case !*item.HasTestCase:
				outcome = " non-test feedback."
			case item.Positive == nil:
				outcome = " NOT EXECUTED (test case)."
			case *item.Positive:
				outcome = " PASS (test case)."
			default:
				outcome = " FAIL (test case)."
			}
			credits := strconv.FormatFloat(item.Credits, 'g', -1, 64)
			if !strings.ContainsAny(credits, ".e") {
				credits += ".0"
			}
			lines[i] = fmt.Sprintf("Case: %s.%s Credits: %s. Info: %s",
				pythonValue(item.TestCaseName), outcome, credits, pythonValue(item.Text))
		}
		return strings.Join(lines, "\n")
	})
}

func repositoryTool(repository map[string]string) tool {
	return noArgTool("repository_files", describeTool("repository_files"), func() any {
		if len(repository) == 0 {
			return "No repository content available."
		}
		names := slices.Sorted(maps.Keys(repository))
		for i := range names {
			names[i] = "- " + names[i]
		}
		return strings.Join(names, "\n------------\n")
	})
}

func fileLookupTool(repository map[string]string, numberLines bool) tool {
	description := describeTool("file_lookup")
	if numberLines {
		description = describeTool("file_lookup_numbered")
	}
	return tool{
		name: "file_lookup", description: description, parameters: []toolParameter{{name: "file_path", kind: "string"}},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			if len(repository) == 0 {
				return "No repository content available. File content cannot be retrieved.", nil
			}
			path := args.text("file_path")
			text, found := repository[path]
			if !found {
				return "File not found or does not exist in the repository.", nil
			}
			if numberLines {
				var numbered strings.Builder
				for i, line := range splitLines(text) {
					fmt.Fprintf(&numbered, "%4d| %s\n", i+1, strings.TrimRight(line, lineTerminators))
				}
				text = strings.TrimSuffix(numbered.String(), "\n")
			}
			return path + ":\n" + text + "\n", nil
		},
	}
}

// Match str.splitlines(keepends=True), including CRLF and files without a final newline.
const lineTerminators = "\n\r\x0b\x0c\x1c\x1d\x1e\u0085\u2028\u2029"

var linePattern = regexp.MustCompile("[^" + lineTerminators + "]*(?:\r\n|[" + lineTerminators + "]|$)")

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return linePattern.FindAllString(text, -1)
}

type logRedaction struct {
	pattern     *regexp.Regexp
	replacement string
}

var logRedactions = []logRedaction{
	{regexp.MustCompile(`(?i)(api[_-]?key|apikey|api[_-]?secret)['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_\-]+`), "[REDACTED_API_KEY]"},
	{regexp.MustCompile(`(?i)(password|passwd|pwd)['"]?\s*[:=]\s*['"]?[^\s'"]+`), "[REDACTED_PASSWORD]"},
	{regexp.MustCompile(`(?i)(token|auth[_-]?token|access[_-]?token)['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_\-.]+`), "[REDACTED_TOKEN]"},
	{regexp.MustCompile(`(?i)(secret|private[_-]?key)['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_\-]+`), "[REDACTED_SECRET]"},
	{regexp.MustCompile(`(?i)Bearer\s+[\p{L}\p{N}_\-.]+`), "Bearer [REDACTED_TOKEN]"},
	{regexp.MustCompile(`(?i)(ssh-rsa|ssh-ed25519)\s+[\p{L}\p{N}_+/=]+`), "[REDACTED_SSH_KEY]"},
	{regexp.MustCompile(`(?i)AKIA[0-9A-Z]{16}`), "[REDACTED_AWS_ACCESS_KEY]"},
	{regexp.MustCompile(`(?i)aws[_-]?secret[_-]?access[_-]?key['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_+/=]+`), "[REDACTED_AWS_SECRET]"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9][A-Za-z0-9_-]{7,}\b`), "[REDACTED_TOKEN]"},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{8,}\b`), "[REDACTED_TOKEN]"},
}

func buildLogsTool(submission *api.ProgrammingSubmissionDTO) tool {
	const name = "get_build_logs_analysis_tool"
	return noArgTool(name, describeTool(name), func() any {
		if submission == nil {
			return "No build logs available."
		}
		if !submission.BuildFailed {
			return "The build was successful."
		}
		entries := api.Value(submission.BuildLogEntries)
		var lines []string
		const maxLines, maxLength = 200, 500
		for i, entry := range entries {
			message := api.Value(entry.Message)
			if entry.Message == nil {
				message = jsonText(entry)
			}
			if strings.Contains(message, "~~~~~~~~~") {
				continue
			}
			for _, redaction := range logRedactions {
				message = redaction.pattern.ReplaceAllString(message, redaction.replacement)
			}
			if clipped := clipRunes(message, maxLength); len(clipped) < len(message) {
				message = clipped + "... [truncated]"
			}
			lines = append(lines, message)
			if len(lines) == maxLines {
				if remaining := len(entries) - i - 1; remaining > 0 {
					lines = append(lines, fmt.Sprintf("... [%d more log entries truncated]", remaining))
				}
				break
			}
		}
		if len(lines) == 0 {
			return "The build failed, but no build logs were available."
		}
		return strings.Join(lines, "\n")
	})
}
