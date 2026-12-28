package ingest

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/ls1intum/Pyris/internal/callback"
)

func commandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	// yt-dlp launches FFmpeg for merging. Cancel both when Artemis revokes
	// the job so no process writes to the temporary directory after cleanup.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		// The last lines name the reason. FFmpeg can repeat a warning per frame.
		message := callback.RedactURLs(strings.TrimSpace(stderr.String()))
		return output, fmt.Errorf("%s: %w: %s", name, err, message[max(0, len(message)-1000):])
	}
	return output, nil
}

func timedCommand(ctx context.Context, seconds int, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	return commandOutput(ctx, name, args...)
}
