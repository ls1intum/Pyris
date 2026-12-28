// Package answer reads the answer of a model to a global search.
//
// The prompt numbers the sources, and the model writes a number behind each
// statement, for example "A stack is a list.[2]". The package separates the
// text from everything else that models write, finds out which sources were
// used, and decides whether the text is an answer at all.
//
// Older prompts asked for JSON. Models still return it sometimes, so this form
// is understood as well.
//
// It works on text only and knows neither the sources nor the database. The
// package search uses it. The chat has another kind of markers, see the package
// citation.
package answer
