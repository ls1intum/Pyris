package tutor

func textOr(text *string, fallback string) string {
	if text != nil && *text != "" {
		return *text
	}
	return fallback
}
