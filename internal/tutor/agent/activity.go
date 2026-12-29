package agent

// This file reports to the student what the model is doing.

import (
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

// Activity is one call of a tool as Artemis shows it.
type Activity struct {
	// ID is unique within one answer.
	ID string `json:"id"`
	// Kind is always "TOOL" at present.
	Kind string `json:"kind"`
	// Name is the name of the tool.
	Name string `json:"name"`
	// State is "RUNNING", "FINISHED" or "FAILED".
	State string `json:"state"`
	// Detail is the search query for a search, otherwise empty.
	Detail string `json:"detail,omitempty"`
	// Result is a short count such as "3 FAQs", otherwise empty.
	Result string `json:"result,omitempty"`
	// DurationMillis is nil while the tool is running.
	DurationMillis *int64 `json:"durationMillis,omitempty"`
}

// ActivityTracker collects the activities of one answer and sends the whole
// list after every change. Pipelines without such a list use a nil tracker,
// whose methods do nothing. It is used by one goroutine.
type ActivityTracker struct {
	Reporter callback.Reporter
	// Activities are in the order in which the calls began.
	Activities []Activity
	// started contains the start of each activity.
	started []time.Time
	// Sequence grows with every message, so that Artemis can tell which list is
	// newer. Increase it before you send a list yourself.
	Sequence int
	// assignedCount is the number of activities that already belong to a
	// message.
	assignedCount int
}

// start adds a running activity and returns its index for finish.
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

// finish ends an activity. state is "FINISHED" or "FAILED".
func (a *ActivityTracker) finish(index int, state, result string) {
	if a == nil || index < 0 {
		return
	}
	activity := &a.Activities[index]
	duration := time.Since(a.started[index]).Milliseconds()
	activity.State, activity.Result, activity.DurationMillis = state, result, &duration
	a.report()
}

// report sends the whole list with the next number, and does not wait until
// Artemis has it.
func (a *ActivityTracker) report() {
	a.Sequence++
	a.Reporter.Progress(callback.Fields{"activities": append([]Activity{}, a.Activities...), "activitySeq": a.Sequence})
}

// ToolActivities returns all calls of tools in this answer so far.
func (a *ActivityTracker) ToolActivities() []Activity {
	toolActivities := make([]Activity, 0, len(a.Activities))
	for _, activity := range a.Activities {
		if activity.Kind == "TOOL" {
			toolActivities = append(toolActivities, activity)
		}
	}
	return toolActivities
}

// NextToolActivities returns the calls since the last time it was called. An
// answer can consist of several messages, and each shows the calls before it.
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

// toolDetail returns what a student may see of the arguments: the query of a
// search, up to 120 characters. The search tools declare only query, and two
// other names are read as well.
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

// resultSummary counts what a search has found. The format of the text comes
// from package citation.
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
