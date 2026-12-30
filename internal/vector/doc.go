// Package vector is the client for the vector database Weaviate.
//
// Pyris stores lecture content and FAQs in five collections and finds them
// again by meaning and by keywords. This package creates the collections,
// writes, reads, searches and deletes rows, and repeats operations while the
// database is overloaded.
//
// It knows the structure of the collections, but not the rules for their
// content. Which rows belong together, which are visible to a student and when
// old ones are removed is decided in internal/ingest and internal/search. It
// also does not compute vectors, see internal/llm.
//
// # Main types
//
//   - [Client] is the connection. One client serves the whole process.
//   - [Object] is a row that is written.
//   - [Hit] is a row that was found.
//   - [Query] and [Filter] describe a search.
//
// Weaviate has two interfaces. The schema, writes and requests for a single row
// use HTTP. Searches, the check of many rows in [Client.ConfirmStored] and bulk
// deletes use gRPC. Callers do not notice the difference.
//
// # Several installations in one database
//
// One Pyris can serve several Artemis installations, so a row carries the
// address of its installation. Only old FAQs can lack it. In older collections,
// Weaviate splits this address into words, and a filter for one installation can
// also match a similar address. [Client.InstanceFilter] and
// [Client.HasExactBaseURLs] deal with this. A caller that changes or shows rows
// must check the address again unless the match is exact.
//
// # Compatibility
//
// The names of collections and properties are shared with stored data and with
// the Python version of Pyris, which must be able to read everything after a
// rollback. [Client.EnsureSchema] therefore only adds what is missing and never
// removes anything.
//
// # Repetition
//
// All operations with the same context share one budget for pauses, see
// [WithRetryBudget].
package vector
