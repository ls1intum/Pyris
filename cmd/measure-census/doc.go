// Command measure-census measures how long the census of a large course takes.
//
// Artemis regularly asks Pyris which lecture units of a course are stored. For
// a large course, this means reading many rows and confirming their IDs. The
// command writes the rows of an artificial course into a local Weaviate, runs
// the census several times and checks the result and the time.
//
// It accepts only a database on this machine, and it removes its rows
// afterwards. No model is called. APPLICATION_YML_PATH must name an application
// file with the address of the database.
//
// The report is printed as JSON. The exit code is 1 if the census takes 30
// seconds or more on average, or if rows are missing. Run it with -help for the
// size of the course.
package main
