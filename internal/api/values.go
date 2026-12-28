package api

// Value returns the value of an optional property, or the zero value if absent.
func Value[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

func Ptr[T any](v T) *T { return &v }

func TextOr(text *string, fallback string) string {
	if text != nil && *text != "" {
		return *text
	}
	return fallback
}
