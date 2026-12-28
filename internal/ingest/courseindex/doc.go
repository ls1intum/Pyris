// Package courseindex reads and replaces the rows that belong to one lecture
// unit or one FAQ.
//
// Several installations of Artemis share one database, and an old collection
// cannot compare their addresses exactly. [Store] adds the owner to every
// query, compares the address of every row, and removes rows from the result
// that exist only in the search index. Code that goes past it to the database
// has to compare the addresses itself, for example the deletion of an FAQ and
// the census.
//
// The main types are:
//
//   - [Owner]: whose rows they are
//   - [Store]: reading, writing, checking and deleting rows
//   - [Replacement]: what is stored and what will be stored
//
// The package does not know what the rows mean. The other packages of
// internal/ingest decide that. It uses vector.
package courseindex
