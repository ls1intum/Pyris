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
	enabled     bool
	once        sync.Once
	open        sync.Map
	lastRestart string
	exit        func(int)
	alert       func(string, string)
}

type watchdogKey struct{}

// WithWatchdog tracks accepted runs for graceful shutdown even when the
// operator has disabled automatic restarts for stuck model requests.
func WithContext(parent context.Context, enabled bool) context.Context {
	w := &watchdog{
		enabled:     enabled,
		lastRestart: filepath.Join(os.TempDir(), "pyris-watchdog-last-restart"),
		exit:        os.Exit, alert: notifyOperator,
	}
	return context.WithValue(parent, watchdogKey{}, w)
}

// TrackRun allows a restart to notify Artemis instead of leaving open chats
// waiting for a response that can no longer arrive.
func TrackRun(ctx context.Context, fail func()) func() {
	w, _ := ctx.Value(watchdogKey{}).(*watchdog)
	if w == nil {
		return func() {}
	}
	token := new(int)
	w.open.Store(token, fail)
	return func() { w.open.Delete(token) }
}

func WatchModelCall(ctx context.Context) func() {
	w, _ := ctx.Value(watchdogKey{}).(*watchdog)
	if w == nil || !w.enabled {
		return func() {}
	}
	finished := make(chan struct{})
	after := context.AfterFunc(ctx, func() {
		select {
		case <-finished:
			return
		case <-time.After(15 * time.Second):
			w.once.Do(w.trip)
		}
	})
	return func() { after(); close(finished) }
}

func (w *watchdog) trip() {
	slog.Error("Model HTTP transport did not return after cancellation")
	if info, err := os.Stat(w.lastRestart); err == nil && time.Since(info.ModTime()) < 30*time.Minute {
		w.alert("Model transport blocked again within 30 minutes. Manual intervention required.", "1")
		return
	}
	if err := os.WriteFile(w.lastRestart, []byte(time.Now().UTC().Format(time.RFC3339)), 0600); err != nil {
		slog.Warn("Could not record watchdog restart")
	}
	_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
	w.notify(10 * time.Second)
	w.alert("Restarting after the model transport ignored cancellation.", "-1")
	w.exit(70)
}

// NotifyRestart gives open runs a final chance to deliver their failure
// before the process cancels model calls and closes its network clients.
func NotifyRestart(ctx context.Context) {
	if w, ok := ctx.Value(watchdogKey{}).(*watchdog); ok {
		w.notify(5 * time.Second)
	}
}

func (w *watchdog) notify(timeout time.Duration) {
	var pending sync.WaitGroup
	w.open.Range(func(_, fail any) bool { pending.Go(fail.(func())); return true })
	done := make(chan struct{})
	go func() { pending.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

func notifyOperator(message, priority string) {
	token, user := os.Getenv("PYRIS_PUSHOVER_APP_TOKEN"), os.Getenv("PYRIS_PUSHOVER_USER_KEY")
	if token == "" || user == "" {
		return
	}
	name := os.Getenv("PYRIS_ALERT_NAME")
	if name == "" {
		name = "pyris"
	}
	data := url.Values{"token": {token}, "user": {user}, "title": {name + ": model transport"}, "message": {message}, "priority": {priority}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.pushover.net/1/messages.json", strings.NewReader(data.Encode()))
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
