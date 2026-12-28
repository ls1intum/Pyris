// Package transcript turns the transcript of a lecture video into searchable
// text.
//
// [Preparer.Prepare] groups the transcript by slide, cuts a long group where
// the topic changes, and adds a summary and a vector to every chunk. If the
// stored rows already contain the same transcript, it calls no model.
//
// The result is a [Plan]. The package writes nothing. Package ingest stores the
// plan, and package summary continues with it. The transcript itself comes from
// Artemis or from package video.
//
// The rows have the printed slide number as their page number, because it was
// read from the video. It is -1 where the video shows no number.
package transcript
