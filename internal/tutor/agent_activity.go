package tutor

import (
	"strconv"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/callback"
)

type activity struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	State          string `json:"state"`
	Detail         string `json:"detail,omitempty"`
	Result         string `json:"result,omitempty"`
	DurationMillis *int64 `json:"durationMillis,omitempty"`
}

type activityTracker struct {
	reporter callback.Reporter
	items    []activity
	started  []time.Time
	seq      int
	assigned int
}

func (a *activityTracker) start(kind, name, detail string) int {
	if a == nil {
		return -1
	}
	handle := len(a.items)
	a.items = append(a.items, activity{
		ID: "act-" + strconv.Itoa(handle+1), Kind: kind, Name: name, State: "RUNNING", Detail: detail,
	})
	a.started = append(a.started, time.Now())
	a.progress()
	return handle
}

func (a *activityTracker) finish(handle int, state, result string) {
	if a == nil || handle < 0 {
		return
	}
	item := &a.items[handle]
	duration := time.Since(a.started[handle]).Milliseconds()
	item.State, item.Result, item.DurationMillis = state, result, &duration
	a.progress()
}

func (a *activityTracker) progress() {
	a.seq++
	a.reporter.Progress(callback.Fields{"activities": append([]activity{}, a.items...), "activitySeq": a.seq})
}

func (a *activityTracker) dropCommandActivities() []activity {
	items := make([]activity, 0, len(a.items))
	for _, item := range a.items {
		if item.Kind == "TOOL" {
			items = append(items, item)
		}
	}
	return items
}

func (a *activityTracker) nextMessageActivities() []activity {
	items := make([]activity, 0, len(a.items)-a.assigned)
	for _, item := range a.items[a.assigned:] {
		if item.Kind == "TOOL" {
			items = append(items, item)
		}
	}
	a.assigned = len(a.items)
	return items
}

func curatedToolDetail(name string, args toolArguments) string {
	switch name {
	case "lecture_content_retrieval", "faq_content_retrieval":
		for _, field := range []string{"query", "student_query", "input"} {
			if text, ok := args[field].(string); ok {
				return clipRunes(strings.TrimSpace(text), 120)
			}
		}
	}
	return ""
}

func curatedToolResult(name, text string) string {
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
