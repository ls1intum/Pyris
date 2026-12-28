package tutor

import (
	"encoding/json"
	"strings"
	"testing"
)

func apiJSON[T any](t *testing.T, data string) T {
	t.Helper()
	var result T
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func assertContains(t *testing.T, actual, part string) {
	t.Helper()
	if !strings.Contains(actual, part) {
		t.Errorf("missing %q in %q", part, actual)
	}
}
