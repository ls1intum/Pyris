package courseindex

// This file compares stored properties with wanted ones. The database returns
// nil for a missing property and a string for a date.

import "time"

// EqualOptional reports whether both values are missing or both are equal.
func EqualOptional[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// Optional returns a property, or nil if it is missing or has another type.
func Optional[T any](properties map[string]any, field string) *T {
	value, ok := properties[field].(T)
	if !ok {
		return nil
	}
	return &value
}

// sameIndexedProperty reports whether a property was indexed as it was written.
// A nil pointer means that the property is missing.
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

// SameDate reports whether a stored date is the wanted moment. Time zones can
// differ. Nil means no date.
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
