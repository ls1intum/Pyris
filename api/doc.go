// Package contract holds the OpenAPI document of the Pyris API.
//
// The document openapi.json is the single description of the HTTP interface
// between Artemis and Pyris. The types in internal/api are generated from it,
// requests are validated against it, and the server returns it under its
// documentation route. Artemis generates its client from the same file.
//
// The package only embeds the file, so that the binary does not have to find it
// on disk. The packages internal/api and internal/server use it.
package contract
