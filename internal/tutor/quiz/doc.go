// Package quiz generates multiple-choice questions and puts them into an
// answer.
//
// The chat creates a [Generator] when its model calls the tool for a quiz. The
// questions are written by a separate request to a model, because the answer of
// the chat is ordinary text and a question has a strict form. The chat model
// does not see the questions. It gets the word [Placeholder], writes it into
// its answer, and [Insert] replaces it.
//
// The form of a question is defined in package conversation, which also
// describes it to the model in later messages.
package quiz
