package telemetry

import "testing"

func TestWatchdogNotifiesOpenRunsAndHonorsRestartInterval(t *testing.T) {
	ctx := WithWatchdog(t.Context(), true)
	w := ctx.Value(watchdogKey{}).(*watchdog)
	w.lastRestart = t.TempDir() + "/restart"
	var exits, notified int
	var priorities []string
	w.exit = func(code int) {
		if code != 70 {
			t.Errorf("unexpected exit %d", code)
		}
		exits++
	}
	w.alert = func(message, priority string) { priorities = append(priorities, priority) }
	done := TrackRun(ctx, func() { t.Error("already-closed run notified") })
	done()
	defer TrackRun(ctx, func() { notified++ })()
	w.trip()
	w.trip()
	if exits != 1 || notified != 1 || len(priorities) != 2 || priorities[0] != "-1" || priorities[1] != "1" {
		t.Fatal("incorrect restart policy")
	}
}
