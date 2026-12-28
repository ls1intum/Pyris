// Package modeltext translates between Go values and the text that models read
// and write.
//
// Models often do not write exactly what was asked for. They add a Markdown
// fence or a sentence around JSON, or break a line within a string.
// [UnwrapJSON], [ScanJSON], [CutObject] and [OuterObject] find the value
// nevertheless. Which one fits depends on the prompt:
//
//   - UnwrapJSON: the whole answer should be one value
//   - OuterObject: one object, possibly with text around it
//   - ScanJSON: a value somewhere in the text, and several are possible
//   - CutObject: several objects one after the other that are not quite valid
//
// [ResponseFormat] and the functions for schemas describe to a model what it
// has to write.
//
// The package does not know any prompt and does not call a model. All pipelines
// in tutor use it.
package modeltext
