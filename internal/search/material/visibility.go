package material

// This file decides what a student may see at a moment. All dates come from
// Artemis.

import (
	"encoding/json"
	"time"

	"github.com/ls1intum/Pyris/internal/vector"
)

// visibleAt reports whether a stored date has been reached. A missing date
// means that there is no limit. A date that cannot be read hides the content,
// because that is the safe mistake.
func visibleAt(date any, now time.Time) bool {
	if date == nil {
		return true
	}
	switch value := date.(type) {
	case time.Time:
		return !value.After(now)
	case string:
		for _, format := range []string{
			time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", time.DateOnly,
		} {
			if parsed, err := time.Parse(format, value); err == nil {
				return !parsed.After(now)
			}
		}
	}
	return false
}

// UnitReleased reports whether a lecture unit has been released.
func UnitReleased(hit vector.Hit, now time.Time) bool {
	return visibleAt(hit.Properties["release_date"], now)
}

// SlideVisible reports whether a slide, or the summary of a slide, is not
// hidden at the moment.
func SlideVisible(hit vector.Hit, now time.Time) bool {
	return visibleAt(hit.Properties["hidden_until"], now)
}

// TranscriptionVisible reports whether a part of a transcript may be shown.
// What is said about a hidden slide must be hidden too.
//
// slides are the slides with the same printed number. All of them have to be
// visible, because it is not known which one was shown. If there is none, the
// part cannot be assigned to a slide, and it is hidden as long as any slide of
// the unit is hidden. A part of a video without slides is always visible.
func TranscriptionVisible(hit, unit vector.Hit, slides []vector.Hit, now time.Time) bool {
	page := Number(hit.Properties, "page_number")
	if page == nil {
		return false
	}
	if *page <= 0 {
		return true
	}
	if len(slides) > 0 {
		for _, slide := range slides {
			if !SlideVisible(slide, now) {
				return false
			}
		}
		return true
	}
	raw := unit.Properties["slide_visibility"]
	if raw == nil {
		return true
	}
	var snapshot map[string]any
	text, ok := raw.(string)
	if !ok || json.Unmarshal([]byte(text), &snapshot) != nil || snapshot == nil {
		return false
	}
	for _, hiddenUntil := range snapshot {
		if !visibleAt(hiddenUntil, now) {
			return false
		}
	}
	return true
}
