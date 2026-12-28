// Package materialtools contains the tools that connect the model with the
// course content.
//
//   - [SearchTools] searches lectures and FAQs. The chat and the discussion
//     pipelines use it.
//   - [LectureView] knows which slide and which moment of a video the student
//     sees. It can read this position and move the student to another one. Only
//     the chat uses it.
//
// The two work together: the model may move the student only to a position that
// a search has returned before. A wrong number would open an unrelated slide.
//
// The search itself is the task of internal/search. This package formats its
// results for the model with package citation, remembers them, and limits how
// often the model searches.
package materialtools
