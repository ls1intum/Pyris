package tutortest

// This file contains small helpers for tests.

import (
	"encoding/json"
	"strings"
	"testing"
)

// Decode reads a value from JSON, as Artemis sends it. It fails the test if the
// JSON is not valid.
func Decode[T any](t *testing.T, data string) T {
	t.Helper()
	var result T
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// AssertContains reports an error if part does not occur in actual.
func AssertContains(t *testing.T, actual, part string) {
	t.Helper()
	if !strings.Contains(actual, part) {
		t.Errorf("missing %q in %q", part, actual)
	}
}
