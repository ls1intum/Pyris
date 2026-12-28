// Package chat answers messages of students. This is the main function of Iris.
//
// [Service.Answer] handles one message in a chat about a course, a lecture, a
// programming exercise or a text exercise:
//
//   - Find out what the course has to offer and what the student is looking at.
//   - Build the messages: the system prompt, the conversation, and what is only
//     true at this moment.
//   - Let the model work with its tools, see package agent. The student sees
//     the calls and, if possible, the text while it is written.
//   - In a programming exercise, let a second model remove code that would
//     solve the task, see [chatRun.reviewDraft].
//   - Turn the source markers into citations and put in the quiz.
//   - Send the answer. The title of the chat, follow-up questions and a summary
//     of a long conversation come later, so the student does not wait for them.
//
// The state of one answer is in [chatRun]. The model can change it with its
// tools: it can switch to another exercise or lecture, generate a quiz, or move
// the view of the student. Every step after the loop has to respect a switch.
//
// # What a student must never see
//
// The model works with internal markers: source numbers and the placeholder for
// a quiz. The finished answer has citations and the quiz in their place. While
// an answer is streamed, [cleanDraft] removes both. The text that a model
// writes before it calls a tool is sent as a message of its own, without the
// source numbers.
//
// An answer about a programming exercise can contain a solution. The first draft
// is not streamed, but goes to [chatRun.reviewDraft]. The student only gets it
// if the second model accepts it or if the review fails. A new version by the
// second model can be streamed.
//
// # Neighbors
//
// Package tutor calls this package. It uses agent for the loop, conversation
// for the history, materialtools and artemistools for the tools, and quiz,
// prompts and replylanguage. It does not know the database or a provider.
package chat
