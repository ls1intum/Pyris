package api

// This file contains small functions for the optional properties of the
// generated types.

// Value returns what value points to, or the zero value of T if the property
// was missing or null.
func Value[T any](value *T) T {
	if value == nil {
		var zero T
		return zero
	}
	return *value
}

// Ptr returns a pointer to a copy of value. Optional properties need one, and
// Go has no pointer to a constant.
func Ptr[T any](value T) *T { return &value }

// TextOr returns the text, or fallback if the text is missing or empty.
func TextOr(text *string, fallback string) string {
	if text != nil && *text != "" {
		return *text
	}
	return fallback
}
