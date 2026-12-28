package artemistools

// This file shows the output of a failed build.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// logRedaction replaces a secret in a build log.
type logRedaction struct {
	pattern     *regexp.Regexp
	replacement string
}

// logRedactions are applied to every line in this order. A build can print
// passwords and keys, and they must not be sent to a model.
var logRedactions = []logRedaction{
	{regexp.MustCompile(`(?i)(api[_-]?key|apikey|api[_-]?secret)['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_\-]+`), "[REDACTED_API_KEY]"},
	{regexp.MustCompile(`(?i)(password|passwd|pwd)['"]?\s*[:=]\s*['"]?[^\s'"]+`), "[REDACTED_PASSWORD]"},
	{regexp.MustCompile(`(?i)(token|auth[_-]?token|access[_-]?token)['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_\-.]+`), "[REDACTED_TOKEN]"},
	{regexp.MustCompile(`(?i)(secret|private[_-]?key)['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_\-]+`), "[REDACTED_SECRET]"},
	{regexp.MustCompile(`(?i)Bearer\s+[\p{L}\p{N}_\-.]+`), "Bearer [REDACTED_TOKEN]"},
	{regexp.MustCompile(`(?i)(ssh-rsa|ssh-ed25519)\s+[\p{L}\p{N}_+/=]+`), "[REDACTED_SSH_KEY]"},
	{regexp.MustCompile(`(?i)AKIA[0-9A-Z]{16}`), "[REDACTED_AWS_ACCESS_KEY]"},
	{regexp.MustCompile(`(?i)aws[_-]?secret[_-]?access[_-]?key['"]?\s*[:=]\s*['"]?[\p{L}\p{N}_+/=]+`), "[REDACTED_AWS_SECRET]"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9][A-Za-z0-9_-]{7,}\b`), "[REDACTED_TOKEN]"},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{8,}\b`), "[REDACTED_TOKEN]"},
}

// BuildLogs returns the tool for the build log of a submission, which can be
// nil. The model reads at most 200 lines with 500 characters each.
func BuildLogs(submission *api.ProgrammingSubmissionDTO) agent.Tool {
	const name = "get_build_logs_analysis_tool"
	return agent.ToolWithoutArguments(name, prompts.ToolDescription(name), func() any {
		if submission == nil {
			return "No build logs available."
		}
		if !submission.BuildFailed {
			return "The build was successful."
		}
		entries := api.Value(submission.BuildLogEntries)
		var lines []string
		const maxLines, maxLength = 200, 500
		for i, entry := range entries {
			message := api.Value(entry.Message)
			if entry.Message == nil {
				message = modeltext.JSON(entry)
			}
			// Compilers underline a position with these characters.
			if strings.Contains(message, "~~~~~~~~~") {
				continue
			}
			for _, redaction := range logRedactions {
				message = redaction.pattern.ReplaceAllString(message, redaction.replacement)
			}
			if clipped := pythontext.Prefix(message, maxLength); len(clipped) < len(message) {
				message = clipped + "... [truncated]"
			}
			lines = append(lines, message)
			if len(lines) == maxLines {
				if remaining := len(entries) - i - 1; remaining > 0 {
					lines = append(lines, fmt.Sprintf("... [%d more log entries truncated]", remaining))
				}
				break
			}
		}
		if len(lines) == 0 {
			return "The build failed, but no build logs were available."
		}
		return strings.Join(lines, "\n")
	})
}
