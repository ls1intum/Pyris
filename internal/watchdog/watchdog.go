package watchdog

// This file contains the whole package.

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

// watchdog is the state for one process. It is stored in the context, because
// the model calls that it watches are far away from the place that creates it.
type watchdog struct {
	// enabled is the setting watchdog_enabled. Open runs are tracked even if it
	// is false, because a shutdown needs them.
	enabled bool
	// restartOnce makes sure that several blocked calls cause one restart.
	restartOnce sync.Once
	// openRuns contains a function for each open run that reports its failure
	// to Artemis. The key is only a unique pointer.
	openRuns sync.Map
	// lastRestartFile is a file whose modification time says when the watchdog
	// last ended a process. It survives the restart.
	lastRestartFile string
	// exitProcess is [os.Exit], except in tests.
	exitProcess func(int)
	// alertOperator is [sendPushoverMessage], except in tests.
	alertOperator func(string, string)
}

// contextKey is the key of the watchdog in a context.
type contextKey struct{}

// WithContext returns a context with a new watchdog. Call it once for the
// process. enabled allows restarts.
func WithContext(parent context.Context, enabled bool) context.Context {
	created := &watchdog{
		enabled:         enabled,
		lastRestartFile: filepath.Join(os.TempDir(), "pyris-watchdog-last-restart"),
		exitProcess:     os.Exit, alertOperator: sendPushoverMessage,
	}
	return context.WithValue(parent, contextKey{}, created)
}

// TrackRun registers an open run. Call the returned function when the run has
// ended.
//
// fail has to tell Artemis that the run failed. Without it, a user would wait
// for an answer that never comes. It is called from another goroutine, shortly
// before the process ends. This can happen twice, if a model call hangs during
// a shutdown that takes too long. The second call must not send anything.
func TrackRun(ctx context.Context, fail func()) func() {
	current, _ := ctx.Value(contextKey{}).(*watchdog)
	if current == nil {
		return func() {}
	}
	run := new(int)
	current.openRuns.Store(run, fail)
	return func() { current.openRuns.Delete(run) }
}

// WatchModelCall watches one network call that uses ctx. Call the returned
// function as soon as the call has returned.
//
// If that does not happen within 15 seconds after ctx has ended, the process is
// restarted. There is at most one restart in 30 minutes, see
// [watchdog.restartProcess]. The function does nothing if restarts are not
// allowed.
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

// restartProcess reports the open runs as failed and ends the process with exit
// code 70.
//
// If the last restart was less than 30 minutes ago, a restart does not seem to
// help. The process then keeps running, and the operator gets a message with a
// higher priority. The stacks of all goroutines are written to the standard
// error output before the restart, so that the cause can be found later.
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

// NotifyOpenRuns reports all open runs as failed and waits at most 5 seconds
// for it. Call it before the network clients are closed.
func NotifyOpenRuns(ctx context.Context) {
	if current, ok := ctx.Value(contextKey{}).(*watchdog); ok {
		current.notifyOpenRuns(5 * time.Second)
	}
}

// notifyOpenRuns calls the functions of all open runs in parallel and waits
// until they have returned or the timeout is over.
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

// sendPushoverMessage sends a push message to the operator with the service
// Pushover. It does nothing unless PYRIS_PUSHOVER_APP_TOKEN and
// PYRIS_PUSHOVER_USER_KEY are set. A failure is only logged.
//
// priority is a number of Pushover: "-1" is silent, "1" also gets through in
// quiet hours.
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
