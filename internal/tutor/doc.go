// Package tutor offers all pipelines in which Iris writes text for students,
// tutors and instructors.
//
// [Service] has one method for each request of Artemis and passes it to the
// package that handles it:
//
//   - chat: conversations with students
//   - discussion: questions in the communication of a course
//   - struggle: hints for students who are stuck in an exercise
//   - authoring: help for instructors
//
// All of them return the fields of the last callback, and internal/server sends
// it. The fields contain the usage of the models in tokens, also with an error.
//
// # Packages for the pipelines
//
//   - agent: the loop between a model and its tools
//   - artemistools: tools for the data in a request
//   - materialtools: tools for the content of the course
//   - conversation: stored messages as messages for a model
//   - quiz: multiple-choice questions
//   - confidence: how certain an answer is
//   - replylanguage: the language of an answer
//   - prompts: the templates
//   - modeltext: JSON and Markdown in the text of models
//   - tutortest: replacements for tests
//
// The pipelines do not import each other. They reach the models and the content
// of a course only through the interfaces in package agent. Finding the content
// is the task of internal/search, and talking to providers that of
// internal/llm.
package tutor
