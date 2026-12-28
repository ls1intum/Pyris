package entity

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

type Source struct {
	EntityType   string          `json:"entityType"`
	EntityID     *int            `json:"entityId"`
	Course       *api.CourseInfo `json:"course"`
	Title        string          `json:"title"`
	Snippet      string          `json:"snippet"`
	Link         *string         `json:"link"`
	ExerciseType *string         `json:"exerciseType"`

	ViaPointerTier bool `json:"-"`
	referenceDate  *time.Time
}

var entityLabels = map[string]string{
	"exercise": "Exercise", "lecture": "Lecture", "lecture_unit": "Lecture unit",
	"exam": "Exam", "faq": "FAQ", "channel": "Communication channel",
	"course": "Course", "post": "Post", "answer_post": "Post answer",
}

func Cards(candidates []api.EntityCandidateDTO) []Source {
	result := make([]Source, 0, len(candidates))
	for _, candidate := range candidates {
		var course *api.CourseInfo
		if name := api.Value(candidate.CourseName); candidate.CourseId != nil && name != "" {
			course = &api.CourseInfo{Id: *candidate.CourseId, Name: strings.TrimSpace(name)}
		}
		var referenceDate *time.Time
		for _, date := range []*time.Time{candidate.StartDate, candidate.ReleaseDate, candidate.VisibleDate,
			candidate.ExamStartDate, candidate.ExamVisibleDate, candidate.DueDate, candidate.EndDate} {
			if date != nil {
				referenceDate = date
				break
			}
		}
		result = append(result, Source{
			EntityType: candidate.EntityType, EntityID: candidate.EntityId, Course: course,
			Title: strings.TrimSpace(api.Value(candidate.Title)), Snippet: renderEntityCard(candidate),
			Link: candidate.Link, ExerciseType: candidate.ExerciseType, referenceDate: referenceDate,
		})
	}
	return result
}

func renderEntityCard(candidate api.EntityCandidateDTO) string {
	kind := candidate.EntityType
	label, ok := entityLabels[kind]
	if !ok {
		label = capitalize(strings.ReplaceAll(kind, "_", " "))
	}
	title := strings.TrimSpace(api.Value(candidate.Title))
	head := label
	if title != "" {
		head += ": " + pythontext.Repr(title)
	}
	if exerciseType := api.Value(candidate.ExerciseType); kind == "exercise" && exerciseType != "" {
		head = fmt.Sprintf("%s exercise: %s", capitalize(exerciseType), pythontext.Repr(title))
	}
	if course := api.Value(candidate.CourseName); course != "" && kind != "course" {
		head += " in course " + pythontext.Repr(strings.TrimSpace(course))
	}

	var facts []string
	for _, item := range []struct {
		date *time.Time
		verb string
	}{
		{candidate.VisibleDate, "visible from"}, {candidate.ReleaseDate, "released"},
		{candidate.StartDate, "starts"}, {candidate.DueDate, "due"}, {candidate.EndDate, "ends"},
		{candidate.ExamVisibleDate, "visible from"}, {candidate.ExamStartDate, "exam starts"},
		{candidate.ExamEndDate, "exam ends"},
	} {
		if item.date != nil {
			facts = append(facts, item.verb+" "+item.date.UTC().Format("Monday, 02 January 2006 at 15:04 UTC"))
		}
	}
	if candidate.MaxPoints != nil {
		facts = append(facts, fmt.Sprintf("worth %.6g points", *candidate.MaxPoints))
	}
	if duration := api.Value(candidate.QuizDurationSeconds); duration != 0 {
		facts = append(facts, fmt.Sprintf("quiz duration %d minutes", duration/60))
	}
	if language := api.Value(candidate.ProgrammingLanguage); language != "" {
		facts = append(facts, "programming language "+language)
	}
	if shortName := api.Value(candidate.ShortName); shortName != "" {
		facts = append(facts, "short name "+shortName)
	}
	if kind == "channel" && candidate.ChannelIsPublic != nil {
		visibility := "private"
		if *candidate.ChannelIsPublic {
			visibility = "public"
		}
		facts = append(facts, "a "+visibility+" discussion channel for messages and questions")
	}
	if state := api.Value(candidate.FaqState); state != "" {
		facts = append(facts, "state "+state)
	}
	if unitType := api.Value(candidate.UnitType); unitType != "" {
		facts = append(facts, "unit type "+unitType)
	}
	parts := []string{head + "."}
	if len(facts) > 0 {
		parts = append(parts, "Details: "+strings.Join(facts, "; ")+".")
	}
	passage := api.Value(candidate.Passage)
	if passage == "" {
		passage = api.Value(candidate.Description)
	}
	if description := strings.TrimSpace(passage); description != "" {
		parts = append(parts, pythontext.Prefix(description, 800))
	} else if kind == "lecture" || kind == "lecture_unit" || kind == "exercise" {
		container := "lecture"
		if kind == "exercise" {
			container = "exercise"
		}
		parts = append(parts, "The course materials in this "+container+" cover the topic named in its title.")
	}
	return strings.Join(parts, "\n")
}

func capitalize(value string) string {
	if value == "" {
		return ""
	}
	first, size := utf8.DecodeRuneInString(value)
	return string(unicode.ToTitle(first)) + strings.ToLower(value[size:])
}
