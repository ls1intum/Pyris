// Package citation connects statements of a chat answer with the course content
// they come from.
//
// Every passage that a tool gives to the model carries a source ID. The model
// repeats it behind a statement, for example "[src:3]". After the answer is
// complete, the markers are replaced by the citation blocks that Artemis shows
// as links.
//
// The package formats passages and FAQs for the model, remembers their IDs, and
// processes the markers. It does not search, and it does not write the labels
// of citations. The chat does that with a model.
//
// # The way of a source
//
//   - A [Registry] exists for one answer. [FormatLectureContent] and
//     [FormatFAQs] register each passage and write its ID above it.
//   - [Registry.MarkDelivered] records which passages have really reached the
//     model. A long tool result can be cut.
//   - [CleanDraft] hides the markers while the answer is streamed.
//   - [CitedIDs] returns the sources that the answer uses, and [Render]
//     replaces the markers.
//
// Source markers inside Markdown code stay as they are, because something like
// "arr[src:7]" can be part of a program. Finished citation blocks are removed
// everywhere, because only [Render] may create them.
//
// The global search has its own, simpler markers, see the package answer. tutor
// uses this package.
package citation
