// Package watchdog restarts the process when the network layer hangs.
//
// Every model call has a time limit, and Go's HTTP client normally returns as
// soon as the limit is reached. If it does not, the run is stuck forever, and
// probably every later run as well. Only a new process helps then. The watchdog
// notices this case, tells Artemis that the open runs have failed, tells the
// operator, and ends the process. The container platform starts it again.
//
// A slow model or an ordinary timeout is no reason for a restart. The watchdog
// only counts the time after a call was canceled. If it has already restarted
// the process in the last 30 minutes, it only tells the operator. The setting
// watchdog_enabled allows restarts. Without it, the open runs are still known,
// because an ordinary shutdown needs them.
//
// # How it is used
//
//   - cmd/pyris puts the watchdog into the context of the process with
//     [WithContext].
//   - internal/server registers every accepted run with [TrackRun].
//   - internal/llm wraps every HTTP exchange with [WatchModelCall].
//   - cmd/pyris also calls [NotifyOpenRuns] when an ordinary shutdown takes too
//     long.
//
// The functions do nothing in a context without a watchdog, for example in
// tests. The package imports nothing from this module.
package watchdog
