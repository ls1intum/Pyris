package language

// This file tests the detection against the Python library.

import (
	"encoding/json"
	"os"
	"testing"
)

// TestDetectionParity protects the stored languages. testdata.json contains
// texts with the result of langdetect with seed 0. A different result would
// make unchanged slides look changed.
func TestDetectionParity(t *testing.T) {
	// The lecture pipeline uses langdetect.detect with seed 0.
	var cases []struct {
		Text     string
		Language string
	}
	data, err := os.ReadFile("testdata.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		if got := Detect(tc.Text); got != tc.Language {
			t.Errorf("Detect(%q) = %q, want %q", tc.Text, got, tc.Language)
		}
	}
}

// BenchmarkDetectCourseMaterial measures the detection of a short German text.
func BenchmarkDetectCourseMaterial(b *testing.B) {
	const text = "Die Funktion ruft sich beim kleineren Problem erneut auf. " +
		"Der Basisfall beendet die Rekursion und liefert das Ergebnis. " +
		"Setze zuerst eine Grenze für die Eingabe, dann verfolge die einzelnen Aufrufe."
	Detect(text)
	b.ReportAllocs()
	for b.Loop() {
		Detect(text)
	}
}
