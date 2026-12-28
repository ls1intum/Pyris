// Package api contains the types of the HTTP interface and turns request bodies
// into them.
//
// Artemis sends JSON to Pyris in two ways: as the body of an HTTP request and
// as an ingestion job that the worker claims. Both go through [Decode], so both
// follow the same rules. The rules come from the OpenAPI document in the
// package contract (directory api of the repository).
//
// The package does not know any route and does not check permissions. That is
// the task of internal/server. It also does not define the callbacks that Pyris
// sends back to Artemis, see internal/callback.
//
// # Generated and hand-written code
//
// The file api.gen.go is generated from the OpenAPI document. It contains all
// request and response types and the interface that the server implements. Run
// "go generate ./internal/api" after a change of the document and never edit
// the file by hand. The other files contain what a generator cannot know:
//
//   - [Decode] validates a body and binds it to a generated type
//   - [Credential] is the type of the callback token, which must never be
//     logged
//   - [Value], [Ptr] and [TextOr] help with optional properties, which are
//     pointers in the generated types
//
// # How a body becomes a value
//
// [Decode] parses the JSON, then normalizes it, then validates it against the
// JSON Schema, and then fills the Go type. Normalizing is needed because
// Artemis versions exist that send older property names, numbers as text or
// dates in several notations. The Python service accepted all of them, so Pyris
// still has to.
//
// Nearly every package under internal uses the types. The package itself only
// depends on the contract.
package api
