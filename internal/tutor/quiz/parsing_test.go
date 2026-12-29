package quiz

// This file tests [parseQuestion].

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

// TestQuizParserPythonParity compares the results with those of the Python
// service for right and wrong answers of a model.
func TestQuizParserPythonParity(t *testing.T) {
	// Captured from McqGenerationPipeline._extract_and_validate_json at 8bc9473.
	var fixtures []struct {
		Raw      string
		Expected map[string]any
	}
	data, err := os.ReadFile("testdata/quiz-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for i, fixture := range fixtures {
		got, err := parseQuestion(fixture.Raw)
		if fixture.Expected == nil {
			if err == nil {
				t.Errorf("quiz fixture %d: unexpected success %q", i, modeltext.JSON(got))
			}
			continue
		}
		if err != nil || modeltext.JSON(got) != modeltext.JSON(fixture.Expected) {
			var normalized map[string]any
			_ = json.Unmarshal([]byte(modeltext.JSON(got)), &normalized)
			if err != nil || modeltext.JSON(normalized) != modeltext.JSON(fixture.Expected) {
				t.Errorf("quiz fixture %d: got %s, error %v, want %s", i, modeltext.JSON(normalized), err, modeltext.JSON(fixture.Expected))
			}
		}
	}
}
