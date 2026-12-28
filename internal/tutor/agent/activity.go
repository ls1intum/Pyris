package agent

import (
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

type Activity struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	State          string `json:"state"`
	Detail         string `json:"detail,omitempty"`
	Result         string `json:"result,omitempty"`
	DurationMillis *int64 `json:"durationMillis,omitempty"`
}

type ActivityTracker struct {
	Reporter      callback.Reporter
	Activities    []Activity
	started       []time.Time
	Sequence      int
	assignedCount int
}

func (a *ActivityTracker) start(kind, name, detail string) int {
	if a == nil {
		return -1
	}
	index := len(a.Activities)
	a.Activities = append(a.Activities, Activity{
		ID: "act-" + strconv.Itoa(index+1), Kind: kind, Name: name, State: "RUNNING", Detail: detail,
	})
	a.started = append(a.started, time.Now())
	a.report()
	return index
}

func (a *ActivityTracker) finish(index int, state, result string) {
	if a == nil || index < 0 {
		return
	}
	activity := &a.Activities[index]
	duration := time.Since(a.started[index]).Milliseconds()
	activity.State, activity.Result, activity.DurationMillis = state, result, &duration
	a.report()
}

func (a *ActivityTracker) report() {
	a.Sequence++
	a.Reporter.Progress(callback.Fields{"activities": append([]Activity{}, a.Activities...), "activitySeq": a.Sequence})
}

func (a *ActivityTracker) ToolActivities() []Activity {
	toolActivities := make([]Activity, 0, len(a.Activities))
	for _, activity := range a.Activities {
		if activity.Kind == "TOOL" {
			toolActivities = append(toolActivities, activity)
		}
	}
	return toolActivities
}

func (a *ActivityTracker) NextToolActivities() []Activity {
	toolActivities := make([]Activity, 0, len(a.Activities)-a.assignedCount)
	for _, activity := range a.Activities[a.assignedCount:] {
		if activity.Kind == "TOOL" {
			toolActivities = append(toolActivities, activity)
		}
	}
	a.assignedCount = len(a.Activities)
	return toolActivities
}

func toolDetail(name string, arguments Arguments) string {
	switch name {
	case "lecture_content_retrieval", "faq_content_retrieval":
		for _, field := range []string{"query", "student_query", "input"} {
			if text, ok := arguments[field].(string); ok {
				return pythontext.Prefix(strings.TrimSpace(text), 120)
			}
		}
	}
	return ""
}

func resultSummary(name, text string) string {
	var marker, suffix string
	switch name {
	case "lecture_content_retrieval":
		marker, suffix = "Content:\n---", " sections"
	case "faq_content_retrieval":
		marker, suffix = "[FAQ ID:", " FAQs"
	default:
		return ""
	}
	if count := strings.Count(text, marker); count > 0 {
		return strconv.Itoa(count) + suffix
	}
	return ""
}
