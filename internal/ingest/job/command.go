package job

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

func RunCommand(ctx context.Context, name string, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	// yt-dlp launches FFmpeg for merging. Cancel both when Artemis revokes
	// the job so no process writes to the temporary directory after cleanup.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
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

func RunCommandWithin(ctx context.Context, seconds int, name string, arguments ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	return RunCommand(ctx, name, arguments...)
}
