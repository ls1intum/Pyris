package tutor

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	modelSizePattern = regexp.MustCompile(`(?i)(\d+)\s*b\b`)
	answerPrefix     = regexp.MustCompile(`(?i)^(?:answer|guess)\s*:\s*`)
	probabilityLine  = regexp.MustCompile(`(?i)(?:probability|confidence|p)\s*:\s*(-?\d+(?:\.\d+)?)(\s*%)?`)
)

func isLargeModel(id string) bool {
	lower := strings.ToLower(id)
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

func parseConfidence(answer string) (string, float64) {
	lines := splitLines(strings.TrimSpace(answer))
	for i := len(lines) - 1; i >= 0; i-- {
		if match := probabilityLine.FindStringSubmatch(lines[i]); len(match) > 0 {
			probability, _ := strconv.ParseFloat(match[1], 64)
			if strings.TrimSpace(match[2]) == "%" {
				probability /= 100
			}
			for j := range i {
				lines[j] = strings.TrimRight(lines[j], lineTerminators)
			}
			if text := strings.TrimSpace(answerPrefix.ReplaceAllString(strings.Join(lines[:i], "\n"), "")); text != "" {
				return text, unitInterval(probability)
			}
			return answer, unitInterval(probability)
		}
	}
	return answer, 0
}

func unitInterval(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return max(0, min(1, v))
}
