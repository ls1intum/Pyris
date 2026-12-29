// Package server is the HTTP interface of Pyris.
//
// It authenticates Artemis, reads and checks requests, and connects each route
// to the package that does the work. The routes and their types are generated
// from the OpenAPI document, see internal/api. [Server] implements the
// generated interface.
//
// The package contains no knowledge about tutoring, search or lectures. It sees
// them through the interfaces [Tutor], [Search] and [Ingestion].
//
// # How a request flows
//
// [Server.Handler] checks the API key and calls the method for the route. There
// are two kinds of routes:
//
//   - A run takes seconds or minutes. The method calls [Server.startRun], which
//     answers with 202 at once. The pipeline runs in the background and sends
//     its progress and result with internal/callback.
//   - A direct request, for example the state of a lecture or the lecture
//     search, is answered in the response.
//
// Every request that names an Artemis installation must name one that the key
// permits, see [permitsInstallation].
//
// # The worker
//
// The package also owns the worker that fetches lectures, because Artemis
// announces itself with the health request. [Server.RunWorker] runs it.
//
// cmd/pyris creates the server and handles start and shutdown.
package server
