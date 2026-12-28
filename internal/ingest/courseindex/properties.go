package courseindex

import "time"

func EqualOptional[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func Optional[T any](properties map[string]any, field string) *T {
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
		return SameDate(actual, value)
	default:
		return actual == wanted
	}
}

func SameDate(stored any, wanted *time.Time) bool {
	if stored == nil {
		return wanted == nil
	}
	text, ok := stored.(string)
	if !ok || wanted == nil {
		return false
	}
	parsed, err := time.Parse(time.RFC3339Nano, text)
	return err == nil && parsed.Equal(*wanted)
}
