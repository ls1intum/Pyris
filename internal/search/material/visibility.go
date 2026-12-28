package material

import (
	"encoding/json"
	"time"

	"github.com/ls1intum/Pyris/internal/vector"
)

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

func UnitReleased(hit vector.Hit, now time.Time) bool {
	return visibleAt(hit.Properties["release_date"], now)
}

func SlideVisible(hit vector.Hit, now time.Time) bool {
	return visibleAt(hit.Properties["hidden_until"], now)
}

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
