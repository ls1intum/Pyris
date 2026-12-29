package watchdog

// This file tests the restart.

import "testing"

// TestWatchdogNotifiesOpenRunsAndHonorsRestartInterval protects the restart
// policy: open runs are reported, finished runs are not, and a second problem
// shortly after a restart only alerts the operator.
func TestWatchdogNotifiesOpenRunsAndHonorsRestartInterval(t *testing.T) {
	ctx := WithContext(t.Context(), true)
	current := ctx.Value(contextKey{}).(*watchdog)
	current.lastRestartFile = t.TempDir() + "/restart"
	var exits, notified int
	var priorities []string
	current.exitProcess = func(code int) {
		if code != 70 {
			t.Errorf("unexpected exit %d", code)
		}
		exits++
	}
	current.alertOperator = func(message, priority string) { priorities = append(priorities, priority) }
	done := TrackRun(ctx, func() { t.Error("already-closed run notified") })
	done()
	defer TrackRun(ctx, func() { notified++ })()
	current.restartProcess()
	current.restartProcess()
	if exits != 1 || notified != 1 || len(priorities) != 2 || priorities[0] != "-1" || priorities[1] != "1" {
		t.Fatal("incorrect restart policy")
	}
}
