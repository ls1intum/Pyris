// Package entity prepares the course information that Artemis adds to a global
// search.
//
// A question such as "when is the exam" cannot be answered from slides. Artemis
// therefore sends matching exercises, exams, lectures, FAQs and channels with
// the question. Artemis has already checked that the user may see them. The
// package turns each of them into a short text for the model, and removes
// copies of the same entity from other semesters.
//
// It does not rank them. The package search does that, together with the
// lecture content.
package entity
