// Package integration compares the Go service with the last Python release.
//
// The tests start both services in Docker with the same configuration and the
// same database, send the same requests to both and compare what comes back:
// the responses, the callbacks, the token counts and the requests to the
// models. They protect two promises. An Artemis server must not notice which of
// the two answers. And after a rollback, the Python service must be able to use
// everything that the Go service has stored.
//
// There is no code in this package besides the tests. They do nothing unless
// PYRIS_PARITY is "true". Run them with the service "parity" in
// integration/compose.yml. The network of the containers has no connection to
// the outside, so no real model or Artemis can be reached.
//
// # How it works
//
// Besides the database, [fakeArtemis] is the only other participant. It plays
// Artemis, receives the callbacks and hands out lecture jobs, and it also plays
// the model provider with fixed answers. [reference] is the Python service,
// [candidate] is the Go service.
package integration
