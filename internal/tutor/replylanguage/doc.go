// Package replylanguage finds the language in which Iris writes the text around
// an answer: the title of a chat, the follow-up questions, the labels of
// citations, and a quiz.
//
// A model answers in the language of the student. The other texts come from
// separate requests that have to be told the language. [Of] takes it from the
// answer itself. [Previous] is for texts that are written before there is an
// answer.
//
// If a text does not show its language clearly, the text before it decides, and
// in the end the language that the user has set in Artemis. All functions
// return the English name of a language, as the prompts use it.
//
// The detection is in internal/language. This package decides when its result
// can be trusted.
package replylanguage
