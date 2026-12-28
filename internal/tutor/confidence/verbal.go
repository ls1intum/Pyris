package confidence

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/pythontext"
)

var (
	modelSizePattern    = regexp.MustCompile(`(?i)(\d+)\s*b\b`)
	answerPrefixPattern = regexp.MustCompile(`(?i)^(?:answer|guess)\s*:\s*`)
	probabilityPattern  = regexp.MustCompile(`(?i)(?:probability|confidence|p)\s*:\s*(-?\d+(?:\.\d+)?)(\s*%)?`)
)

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

func ClampProbability(value float64) float64 {
	if math.IsNaN(value) {
		return 0
	}
	return max(0, min(1, value))
}
