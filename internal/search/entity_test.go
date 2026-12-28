package search

import (
	"reflect"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
)

func TestEntityCardAndSemesterDeduplication(t *testing.T) {
	date := time.Date(2026, 9, 2, 9, 0, 0, 0, time.FixedZone("test", 2*60*60))
	candidate := api.EntityCandidateDTO{
		EntityType: "exercise", Title: api.Ptr("Euler's path"), CourseName: api.Ptr("Algorithms"),
		ExerciseType: api.Ptr("QUIZ"), DueDate: &date, MaxPoints: api.Ptr(4.5), QuizDurationSeconds: api.Ptr(600),
		Passage: api.Ptr("Matching paragraph"), Description: api.Ptr("Description"),
	}
	want := "Quiz exercise: \"Euler's path\" in course 'Algorithms'.\n" +
		"Details: due Wednesday, 02 September 2026 at 07:00 UTC; worth 4.5 points; quiz duration 10 minutes.\nMatching paragraph"
	if got := renderEntityCard(candidate); got != want {
		t.Fatalf("rendered card = %q, want %q", got, want)
	}
	olderDate, recentDate := time.Now().Add(-400*24*time.Hour), time.Now().Add(-10*24*time.Hour)
	older := entitySource{EntityType: "exercise", Title: "Quiz (WS 23/24)", Course: &api.CourseInfo{Id: 1, Name: "Algorithms (WS 23/24)"}, referenceDate: &olderDate}
	recent := entitySource{EntityType: "exercise", Title: "Quiz (SS 24)", Course: &api.CourseInfo{Id: 2, Name: "Algorithms (SS 24)"}, referenceDate: &recentDate}
	items := []entitySource{older, recent}
	if got := dedupeSemesterTwins(items, "quiz deadline"); !reflect.DeepEqual(got, []entitySource{recent}) {
		t.Fatalf("date preference = %#v", got)
	}
	if got := dedupeSemesterTwins(items, "quiz deadline WS 23/24"); !reflect.DeepEqual(got, items) {
		t.Fatalf("semester-qualified query lost a course copy: %#v", got)
	}
	if got := dedupeSemesterTwins(append(items, older), "quiz deadline"); len(got) != 3 {
		t.Fatalf("ambiguous twin grouping lost a course copy: %#v", got)
	}
}
