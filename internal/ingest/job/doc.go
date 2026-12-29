// Package job contains what every step of an ingestion needs while it runs.
//
//   - [Progress] reports the stage to Artemis and collects the usage of the
//     models.
//   - [Models] is the access to the models. [ModelRole] selects one.
//   - [EmbedObjects] adds vectors to rows.
//   - [Parallel] does the same work for many slides at the same time.
//   - [RunCommand] starts a program such as FFmpeg.
//   - [Failure] returns an error with a code that Artemis knows.
//
// The package does not know what a lecture is. Its users are internal/ingest
// and the packages for its steps. It uses callback, llm, vector and guard.
package job
