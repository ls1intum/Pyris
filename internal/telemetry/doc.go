// Package telemetry shows operators what Pyris does: in the log, in Langfuse
// and in Sentry.
//
//   - The log gets one line per event. Lines of a run carry its pipeline and a
//     digest of its run ID.
//   - Langfuse gets a trace for each run, with one entry per model call: model,
//     duration and token counts.
//   - Sentry gets a message for each failed run and, if tracing is on, its
//     duration.
//
// Langfuse and Sentry are optional. A service that is down or slow never delays
// a run. Traces are dropped instead.
//
// # What must not leave the process
//
// Prompts, answers, course material, addresses, error texts and credentials are
// never exported. The run ID is not exported either, because older Artemis
// versions use the callback token as run ID. A digest of it is enough to find
// the same run in the log and in Langfuse.
//
// # How it is used
//
// cmd/pyris calls [NewLogger] and [Init] at startup. internal/server and
// internal/worker call [StartRun] for each run and pass the context on.
// internal/llm calls [RecordCall] for each model call. All three find the
// exporter in the context, so nothing in between has to know it.
package telemetry
