package pythontext

// This file tests the notations that are not obvious from the code.

import "testing"

// TestPythonStringNonprintableCharacters protects the four escape forms of
// [Repr]. A wrong form changes the IDs of stored slide summaries.
func TestPythonStringNonprintableCharacters(t *testing.T) {
	if got := Repr("abc\x1c\x7f\u200b\U000f0000"); got != `'abc\x1c\x7f\u200b\U000f0000'` {
		t.Fatalf("Python type representation: %q", got)
	}
}
