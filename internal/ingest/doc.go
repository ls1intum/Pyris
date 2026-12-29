// Package ingest writes the content of courses to the database and removes it
// again.
//
// [Service] has one method for each request of Artemis. IngestLecture is called
// by internal/worker, which takes the jobs from the queue of Artemis. The other
// methods are called by internal/server. The command measure-census also calls
// LectureCensus.
//
// # How a lecture unit is written
//
// [Service.IngestLecture] connects the steps. Each of them is a package:
//
//   - video creates a missing transcript.
//   - slides reads the PDF. The slides are stored immediately.
//   - transcript cuts and summarizes the transcript. It is stored immediately.
//   - summary summarizes each slide and the unit. The summaries are stored
//     together with the record of the unit.
//
// The models for slides and videos cost the most. If a later step fails, the
// next job finds the stored slides and the stored transcript and continues from
// there. A unit counts as finished only when its record contains the
// fingerprint of the content. The record is written last, and everything is
// read again and checked before Artemis is told that the job has succeeded.
//
// The steps decide with stored rows whether they have to do anything. An
// unchanged unit is therefore checked without a call to a model. This is not
// possible if the request sets ForceReingest or has no fingerprint, or if
// something is missing in the stored rows, for example a summary.
//
// # What always holds
//
// New rows are written and checked before old rows are deleted. A search never
// finds an empty unit because its content is replaced. Only a new visibility
// hides a unit on purpose while its rows change, see
// [Service.UpdateVisibility].
//
// A crash can happen between any two writes. What it leaves behind must never
// look like a finished unit. This is why the first row of a collection is
// marked as unfinished until all others are there, see [Service.replaceRows].
//
// Only one operation changes the rows of a unit at a time, see [keyedLocks].
// The slow preparation of a lecture unit runs without a lock, so a visibility
// update does not have to wait for a model. The writing step reads the names
// and dates again for this reason.
//
// # Nested packages
//
//   - courseindex: access to the rows of a unit or an FAQ
//   - job: progress, models, programs and errors
//   - video, slides, transcript, summary: the steps
//   - census: counts for Artemis
//   - ingesttest: replacements for tests
//
// They do not import this package. Finding the content is the task of
// internal/search.
package ingest
