package tutor

import (
	"encoding/json"
	"os"
	"testing"
)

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
		got, err := parseQuizQuestion(fixture.Raw)
		if fixture.Expected == nil {
			if err == nil {
				t.Errorf("quiz fixture %d: unexpected success %q", i, jsonText(got))
			}
			continue
		}
		if err != nil || jsonText(got) != jsonText(fixture.Expected) {
			var normalized map[string]any
			_ = json.Unmarshal([]byte(jsonText(got)), &normalized)
			if err != nil || jsonText(normalized) != jsonText(fixture.Expected) {
				t.Errorf("quiz fixture %d: got %s, error %v, want %s", i, jsonText(normalized), err, jsonText(fixture.Expected))
			}
		}
	}
}
