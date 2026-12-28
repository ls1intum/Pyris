package confidence

// This file handles a confidence that the model states itself.

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/pythontext"
)

// Patterns for the name of a model and for its answer.
var (
	// modelSizePattern finds the number of parameters in the name of a model,
	// for example 70 in "llama-3-70b".
	modelSizePattern = regexp.MustCompile(`(?i)(\d+)\s*b\b`)
	// answerPrefixPattern matches the word before the answer that the prompts
	// ask for.
	answerPrefixPattern = regexp.MustCompile(`(?i)^(?:answer|guess)\s*:\s*`)
	// probabilityPattern matches the line with the value, as a fraction or in
	// percent.
	probabilityPattern = regexp.MustCompile(`(?i)(?:probability|confidence|p)\s*:\s*(-?\d+(?:\.\d+)?)(\s*%)?`)
)

// IsLargeModel reports whether a model is large enough for the longer of the
// two prompts, by its family or by at least 32 billion parameters.
func IsLargeModel(modelID string) bool {
	lower := strings.ToLower(modelID)
	for _, family := range []string{"gpt-4", "gpt-5", "gpt-oss", "qwen3.8"} {
		if strings.Contains(lower, family) {
			return true
		}
	}
	for _, size := range modelSizePattern.FindAllStringSubmatch(lower, -1) {
		if parameters, err := strconv.Atoi(size[1]); err == nil && parameters >= 32 {
			return true
		}
	}
	return false
}

// FromAnswer separates the answer from the stated confidence. Without a value,
// it returns the whole text and 0.
func FromAnswer(answer string) (string, float64) {
	lines := pythontext.SplitLines(strings.TrimSpace(answer))
	for i := len(lines) - 1; i >= 0; i-- {
		if match := probabilityPattern.FindStringSubmatch(lines[i]); len(match) > 0 {
			probability, _ := strconv.ParseFloat(match[1], 64)
			if strings.TrimSpace(match[2]) == "%" {
				probability /= 100
			}
			for j := range i {
				lines[j] = strings.TrimRight(lines[j], pythontext.LineTerminators)
			}
			if text := strings.TrimSpace(answerPrefixPattern.ReplaceAllString(strings.Join(lines[:i], "\n"), "")); text != "" {
				return text, ClampProbability(probability)
			}
			return answer, ClampProbability(probability)
		}
	}
	return answer, 0
}

// ClampProbability returns the nearest value from 0 to 1, and 0 for NaN.
func ClampProbability(value float64) float64 {
	if math.IsNaN(value) {
		return 0
	}
	return max(0, min(1, value))
}
