// Package search finds course content and answers global searches.
//
// It has two groups of users with different needs:
//
//   - The chat and the other pipelines in tutor search one course for the
//     model. [Service.RetrieveLecture], [Service.RetrieveFAQs],
//     [Service.ContentAt] and [Service.QuizMaterial] return passages, and the
//     model writes the answer.
//   - Artemis has a search field for all courses of a user.
//     [Service.SearchLectures] returns a list of results.
//     [Service.AnswerGlobalSearch] also writes an answer with sources.
//
// The package decides what is relevant and what a user may see. It does not
// write to the database, that is the task of internal/ingest. It does not know
// anything about conversations.
//
// # How a search works
//
// Both groups follow the same steps. The question becomes a vector. Several
// collections are searched at the same time by meaning and by keywords. Rows
// that the user may not see are removed, and more rows are fetched if too few
// are left. A reranker, which is slower but reads the whole text, then puts the
// results in order. If it is not available, the order of the database is used.
//
// The files that begin with lecture, faq and quiz belong to the search in one
// course. The files that begin with global belong to the global search.
//
// # Who may see what
//
// A row must belong to the installation of the request, see
// [vector.Client.InstanceFilter]. The searches for a course show only what a
// student may see, because the answer is written for a student. The global
// search follows the rights that Artemis sends, see [visibilityPolicy].
//
// # Nested packages
//
//   - material: the content that a search returns, and its visibility
//   - citation: source markers in answers of the chat
//   - answer: reading the answer of the model to a global search
//   - entity: course information that Artemis sends with a global search
//   - intent: the decision whether a global search needs an answer
//
// The nested packages do not import this one. internal/server calls it for the
// global search, and tutor calls it through an interface.
package search
