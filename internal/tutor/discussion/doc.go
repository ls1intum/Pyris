// Package discussion helps with questions that students post in the
// communication of a course.
//
// [Service] has two pipelines:
//
//   - SuggestReply helps a tutor who is about to answer. The tutor can talk
//     with Iris about the question and gets suggestions.
//   - AnswerPost writes an answer to the student without a tutor. It adds a
//     confidence, and Artemis decides what happens with the answer.
//
// Both let a model work with tools, see package agent. In contrast to the chat,
// they stream nothing, cite nothing, and do not generate quizzes or titles.
//
// Users can opt out of AI. Artemis marks their answers to a post, and the model
// only sees that something was hidden.
package discussion
