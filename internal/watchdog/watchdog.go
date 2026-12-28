package watchdog

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync"
	"time"
)

// Go's HTTP transport honors context deadlines. The watchdog reacts only
// to a transport that stays blocked after cancellation, never to an ordinary
// timeout or a slow model that is still within its own deadline.
type watchdog struct {
	enabled         bool
	restartOnce     sync.Once
	openRuns        sync.Map
	lastRestartFile string
	exitProcess     func(int)
	alertOperator   func(string, string)
}

type contextKey struct{}

// WithWatchdog tracks accepted runs for graceful shutdown even when the
// operator has disabled automatic restarts for stuck model requests.
func WithContext(parent context.Context, enabled bool) context.Context {
	created := &watchdog{
		enabled:         enabled,
		lastRestartFile: filepath.Join(os.TempDir(), "pyris-watchdog-last-restart"),
		exitProcess:     os.Exit, alertOperator: sendPushoverMessage,
	}
	return context.WithValue(parent, contextKey{}, created)
}

// TrackRun allows a restart to notify Artemis instead of leaving open chats
// waiting for a response that can no longer arrive.
func TrackRun(ctx context.Context, fail func()) func() {
	current, _ := ctx.Value(contextKey{}).(*watchdog)
	if current == nil {
		return func() {}
	}
	run := new(int)
	current.openRuns.Store(run, fail)
	return func() { current.openRuns.Delete(run) }
}

func WatchModelCall(ctx context.Context) func() {
	current, _ := ctx.Value(contextKey{}).(*watchdog)
	if current == nil || !current.enabled {
		return func() {}
	}
	finished := make(chan struct{})
	stopWaiting := context.AfterFunc(ctx, func() {
		select {
		case <-finished:
			return
		case <-time.After(15 * time.Second):
			current.restartOnce.Do(current.restartProcess)
		}
	})
	return func() { stopWaiting(); close(finished) }
}

func (w *watchdog) restartProcess() {
	slog.Error("Model HTTP transport did not return after cancellation")
	if info, err := os.Stat(w.lastRestartFile); err == nil && time.Since(info.ModTime()) < 30*time.Minute {
		w.alertOperator("Model transport blocked again within 30 minutes. Manual intervention required.", "1")
		return
	}
	if err := os.WriteFile(w.lastRestartFile, []byte(time.Now().UTC().Format(time.RFC3339)), 0600); err != nil {
		slog.Warn("Could not record watchdog restart")
	}
	_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
	w.notifyOpenRuns(10 * time.Second)
	w.alertOperator("Restarting after the model transport ignored cancellation.", "-1")
	w.exitProcess(70)
}

// NotifyRestart gives open runs a final chance to deliver their failure
// before the process cancels model calls and closes its network clients.
func NotifyOpenRuns(ctx context.Context) {
	if current, ok := ctx.Value(contextKey{}).(*watchdog); ok {
		current.notifyOpenRuns(5 * time.Second)
	}
}

func (w *watchdog) notifyOpenRuns(timeout time.Duration) {
	var pending sync.WaitGroup
	w.openRuns.Range(func(_, fail any) bool { pending.Go(fail.(func())); return true })
	done := make(chan struct{})
	go func() { pending.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

func sendPushoverMessage(message, priority string) {
	token, user := os.Getenv("PYRIS_PUSHOVER_APP_TOKEN"), os.Getenv("PYRIS_PUSHOVER_USER_KEY")
	if token == "" || user == "" {
		return
	}
	name := os.Getenv("PYRIS_ALERT_NAME")
	if name == "" {
		name = "pyris"
	}
	form := url.Values{"token": {token}, "user": {user}, "title": {name + ": model transport"}, "message": {message}, "priority": {priority}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.pushover.net/1/messages.json", strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("Watchdog alert could not be delivered")
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
}
