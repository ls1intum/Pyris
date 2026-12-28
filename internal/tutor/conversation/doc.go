// Package conversation turns the messages that Artemis has stored into messages
// for a model.
//
// A stored conversation contains more than text: quizzes with the answers of
// the student, commands that have moved the view, changes of the context,
// suggestions for tutors, and summaries of older parts. [ModelMessages]
// describes all of them in words, because a model only understands messages of
// the system, the user and itself.
//
// The other functions choose which part of a conversation a model reads:
// [Recent], [WithContent], [WithoutSummaries], [AfterLatestSummary] and
// [LatestWithin]. They return a new slice or a part of the given one and never
// change a message.
//
// The package also defines the JSON of [QuizQuestion], [PointOut] and
// [Summary], because it reads what the packages quiz, materialtools and chat
// have written before. It calls no model.
package conversation
