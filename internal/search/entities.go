package search

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ls1intum/Pyris/internal/api"
)

type entitySource struct {
	EntityType   string          `json:"entityType"`
	EntityID     *int            `json:"entityId"`
	Course       *api.CourseInfo `json:"course"`
	Title        string          `json:"title"`
	Snippet      string          `json:"snippet"`
	Link         *string         `json:"link"`
	ExerciseType *string         `json:"exerciseType"`

	viaPointerTier bool
	referenceDate  *time.Time
}

var entityLabels = map[string]string{
	"exercise": "Exercise", "lecture": "Lecture", "lecture_unit": "Lecture unit",
	"exam": "Exam", "faq": "FAQ", "channel": "Communication channel",
	"course": "Course", "post": "Post", "answer_post": "Post answer",
}

func renderEntities(candidates []api.EntityCandidateDTO) []entitySource {
	result := make([]entitySource, 0, len(candidates))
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
		result = append(result, entitySource{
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
		head += ": " + quoteTitle(title)
	}
	if ext := api.Value(candidate.ExerciseType); kind == "exercise" && ext != "" {
		head = fmt.Sprintf("%s exercise: %s", capitalize(ext), quoteTitle(title))
	}
	if course := api.Value(candidate.CourseName); course != "" && kind != "course" {
		head += " in course " + quoteTitle(strings.TrimSpace(course))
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
		parts = append(parts, prefixChars(description, 800))
	} else if kind == "lecture" || kind == "lecture_unit" || kind == "exercise" {
		noun := "lecture"
		if kind == "exercise" {
			noun = "exercise"
		}
		parts = append(parts, "The course materials in this "+noun+" cover the topic named in its title.")
	}
	return strings.Join(parts, "\n")
}

func capitalize(value string) string {
	if value == "" {
		return ""
	}
	first, n := utf8.DecodeRuneInString(value)
	return string(unicode.ToTitle(first)) + strings.ToLower(value[n:])
}

func quoteTitle(title string) string {
	delimiter := '\''
	if strings.ContainsRune(title, '\'') && !strings.ContainsRune(title, '"') {
		delimiter = '"'
	}
	var out strings.Builder
	out.WriteRune(delimiter)
	for _, r := range title {
		switch {
		case r == delimiter || r == '\\':
			out.WriteByte('\\')
			out.WriteRune(r)
		case r == '\n':
			out.WriteString("\\n")
		case r == '\r':
			out.WriteString("\\r")
		case r == '\t':
			out.WriteString("\\t")
		case unicode.IsPrint(r):
			out.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&out, "\\x%02x", r)
		case r <= 0xffff:
			fmt.Fprintf(&out, "\\u%04x", r)
		default:
			fmt.Fprintf(&out, "\\U%08x", r)
		}
	}
	out.WriteRune(delimiter)
	return out.String()
}

var (
	semesterSuffix = regexp.MustCompile(`(?i)\s*\((?:ws\s?\d{2}/\d{2}|ss\s?\d{2})\)\s*$`)
	datedQuery     = regexp.MustCompile(`(?i)(?:\bws|\bss)\s?\d{2}|\b20\d{2}\b|semester`)
)

func stripSemester(text string) string {
	text = strings.TrimSpace(text)
	for {
		shorter := semesterSuffix.ReplaceAllString(text, "")
		if shorter == text {
			return strings.ToLower(text)
		}
		text = shorter
	}
}

func dedupeSemesterTwins(sources []entitySource, query string) []entitySource {
	if len(sources) == 0 || datedQuery.MatchString(query) {
		return sources
	}
	type twinKey struct{ kind, course, title string }
	type courseKey struct {
		id      int
		present bool
	}
	type twinGroup struct {
		byCourse map[courseKey][]entitySource
		courses  []courseKey
	}
	groups := make(map[twinKey]*twinGroup)
	var order []twinKey
	for _, source := range sources {
		course, title := "", stripSemester(source.Title)
		var owner courseKey
		if source.Course != nil {
			owner = courseKey{id: source.Course.Id, present: true}
			course = stripSemester(source.Course.Name)
		}
		key := twinKey{source.EntityType, course, title}
		group := groups[key]
		if group == nil {
			group = &twinGroup{byCourse: make(map[courseKey][]entitySource)}
			groups[key] = group
			order = append(order, key)
		}
		if len(group.byCourse[owner]) == 0 {
			group.courses = append(group.courses, owner)
		}
		group.byCourse[owner] = append(group.byCourse[owner], source)
	}
	now := time.Now()
	result := make([]entitySource, 0, len(sources))
	for _, key := range order {
		group := groups[key]
		unique := len(group.courses) > 1
		best := group.byCourse[group.courses[0]][0]
		for _, course := range group.courses {
			items := group.byCourse[course]
			if len(items) != 1 {
				unique = false
				break
			}
			if prefersSemester(items[0], best, now) {
				best = items[0]
			}
		}
		if unique {
			result = append(result, best)
		} else {
			for _, course := range group.courses {
				result = append(result, group.byCourse[course]...)
			}
		}
	}
	return result
}

func prefersSemester(challenger, incumbent entitySource, now time.Time) bool {
	a, b := challenger.referenceDate, incumbent.referenceDate
	if a == nil || b == nil {
		return a != nil
	}
	releasedA, releasedB := !a.After(now), !b.After(now)
	if releasedA != releasedB {
		return releasedA
	}
	if releasedA {
		return a.After(*b)
	}
	return a.Before(*b)
}
