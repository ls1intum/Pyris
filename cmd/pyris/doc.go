// Command pyris is the service behind Iris, the AI tutor of the learning
// platform Artemis.
//
// It answers chats, supports tutors and instructors, searches course content,
// and indexes lectures and FAQs. Artemis is its only client.
//
// Usage:
//
//	pyris [flags]
//
// The flags are:
//
//	-host address
//		The address to listen on. The default is 0.0.0.0.
//	-port number
//		The HTTP port. The default is 8000.
//	-check-config
//		Check the configuration and exit. Nothing is started and no network request is made.
//
// The configuration comes from two files. The environment variables
// APPLICATION_YML_PATH and LLM_CONFIG_PATH contain their paths, see
// internal/config.
//
// Pyris exits with 1 if the configuration is invalid or the server cannot
// start, and with 70 if the watchdog restarts it. SIGINT and SIGTERM start an
// orderly shutdown. SIGUSR1 writes the stacks of all goroutines to the standard
// error output, which helps to find out why a run hangs.
//
// This package only connects the parts. The function serve creates the clients
// for the database and the models, the three services search, tutor and ingest,
// and the server, and passes each of them to those that need it.
package main
