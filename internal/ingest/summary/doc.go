// Package summary writes a summary for each slide and one for the whole lecture
// unit.
//
// A slide often contains only key points, and the explanation was given in the
// lecture. The summary of a slide combines both, so a search finds the slide by
// what was said about it. The summary of the unit is made from these summaries.
//
// [Preparer.Prepare] works with the plans of the packages slides and
// transcript, so it must run after them. If nothing has changed, it takes the
// stored summaries. Package ingest stores the resulting [Plan]. It checks the
// stored rows with [IsComplete] afterwards.
//
// The database and Artemis call these slides segments.
package summary
