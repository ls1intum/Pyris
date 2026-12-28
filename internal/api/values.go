package api

// Value returns the value of an optional property, or the zero value if absent.
func Value[T any](value *T) T {
	if value == nil {
		var zero T
		return zero
	}
	return *value
}

func Ptr[T any](value T) *T { return &value }

func TextOr(text *string, fallback string) string {
	if text != nil && *text != "" {
		return *text
	}
	return fallback
}
