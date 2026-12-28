package ingest

import "testing"

func TestPythonStringNonprintableCharacters(t *testing.T) {
	if got := pythonString("abc\x1c\x7f\u200b\U000f0000"); got != `'abc\x1c\x7f\u200b\U000f0000'` {
		t.Fatalf("Python type representation: %q", got)
	}
}
