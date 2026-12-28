package ingest

import "time"

func equalOptional[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func optionalProperty[T any](properties map[string]any, field string) *T {
	value, ok := properties[field].(T)
	if !ok {
		return nil
	}
	return &value
}

func sameIndexedProperty(actual, wanted any) bool {
	switch value := wanted.(type) {
	case *string:
		if value == nil {
			return actual == nil
		}
		return actual == *value
	case *time.Time:
		return sameDate(actual, value)
	default:
		return actual == wanted
	}
}

func sameDate(raw any, wanted *time.Time) bool {
	if raw == nil {
		return wanted == nil
	}
	s, ok := raw.(string)
	if !ok || wanted == nil {
		return false
	}
	parsed, err := time.Parse(time.RFC3339Nano, s)
	return err == nil && parsed.Equal(*wanted)
}
