package agent

import (
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/pythontext"

	"github.com/ls1intum/Pyris/internal/callback"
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
	Reporter   callback.Reporter
	Activities []Activity
	started    []time.Time
	Sequence   int
	assigned   int
}

func (a *ActivityTracker) start(kind, name, detail string) int {
	if a == nil {
		return -1
	}
	handle := len(a.Activities)
	a.Activities = append(a.Activities, Activity{
		ID: "act-" + strconv.Itoa(handle+1), Kind: kind, Name: name, State: "RUNNING", Detail: detail,
	})
	a.started = append(a.started, time.Now())
	a.progress()
	return handle
}

func (a *ActivityTracker) finish(handle int, state, result string) {
	if a == nil || handle < 0 {
		return
	}
	item := &a.Activities[handle]
	duration := time.Since(a.started[handle]).Milliseconds()
	item.State, item.Result, item.DurationMillis = state, result, &duration
	a.progress()
}

func (a *ActivityTracker) progress() {
	a.Sequence++
	a.Reporter.Progress(callback.Fields{"activities": append([]Activity{}, a.Activities...), "activitySeq": a.Sequence})
}

func (a *ActivityTracker) ToolActivities() []Activity {
	items := make([]Activity, 0, len(a.Activities))
	for _, item := range a.Activities {
		if item.Kind == "TOOL" {
			items = append(items, item)
		}
	}
	return items
}

func (a *ActivityTracker) NextToolActivities() []Activity {
	items := make([]Activity, 0, len(a.Activities)-a.assigned)
	for _, item := range a.Activities[a.assigned:] {
		if item.Kind == "TOOL" {
			items = append(items, item)
		}
	}
	a.assigned = len(a.Activities)
	return items
}

func toolDetail(name string, args Arguments) string {
	switch name {
	case "lecture_content_retrieval", "faq_content_retrieval":
		for _, field := range []string{"query", "student_query", "input"} {
			if text, ok := args[field].(string); ok {
				return pythontext.Prefix(strings.TrimSpace(text), 120)
			}
		}
	}
	return ""
}

func toolResult(name, text string) string {
	var marker, suffix string
	switch name {
	case "lecture_content_retrieval":
		marker, suffix = "Content:\n---", " sections"
	case "faq_content_retrieval":
		marker, suffix = "[FAQ ID:", " FAQs"
	default:
		return ""
	}
	if n := strings.Count(text, marker); n > 0 {
		return strconv.Itoa(n) + suffix
	}
	return ""
}
