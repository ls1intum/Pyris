// Package census counts what the database contains for Artemis.
//
// Artemis compares the result with its own data. It sends content again that is
// missing or outdated, and deletes content that it does not know. A missed
// message is repaired this way. The document
// docs/docs/developer/ingestion-reliability.md explains the fields.
//
// [Reader.Lectures] counts one course and [Reader.FAQs] a whole installation.
// Both only read, and both count a row only if it can be found by its ID. A
// filter can match rows that an interrupted write left behind.
//
// Package ingest offers both functions to internal/server.
package census
