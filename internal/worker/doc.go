// Package worker fetches lecture units from Artemis and runs their ingestion.
//
// Artemis keeps a queue of lecture units that have to be indexed. Pyris asks
// for work instead of being called, so it only takes what it can handle, and
// Artemis can give a unit to another Pyris if this one disappears. The package
// discovers the Artemis installations, claims jobs, renews their leases and
// stops jobs that are no longer wanted.
//
// It does not know how a lecture is indexed. That is the task of the
// [Processor], which is internal/ingest in the running service.
//
// # How it works
//
// An installation announces itself with each health request, see
// [Worker.RegisterInstallation]. It is forgotten after five minutes of silence.
// Two timers run in [Worker.Run]:
//
//   - [Worker.claimJobs] asks one installation after the other for as many jobs
//     as there are free slots, and [Worker.startJobs] starts them.
//   - [Worker.sendHeartbeats] sends the IDs of the running jobs to each
//     installation. This renews the leases. The reply names the jobs that this
//     worker has lost, and they are stopped.
//
// The heartbeat is independent of the progress of a job. The lease can
// therefore be short, even though a video can take an hour.
//
// # Which jobs are stopped
//
//   - Artemis names the job in the reply to a heartbeat.
//   - A newer job for the same lecture unit starts.
//   - The lecture unit is deleted, see [Worker.CancelUnits].
//
// A stopped job sends no result, because its lease belongs to somebody else by
// then.
//
// internal/server creates the worker and forwards the announcements.
package worker
