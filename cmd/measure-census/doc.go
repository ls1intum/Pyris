// Command measure-census measures how long the census of a large course takes.
//
// Artemis regularly asks Pyris which lecture units of a course are stored. For
// a large course, this means reading many rows and checking each one. The
// command writes the rows of an artificial course into a local Weaviate, runs
// the census one by one and in parallel, and compares both the results and the
// times.
//
// It accepts only a database on this machine, and it removes its rows
// afterwards. No model is called. APPLICATION_YML_PATH must name an application
// file with the address of the database.
//
// The report is printed as JSON. The exit code is 1 if the parallel census
// takes 30 seconds or more, if the two results differ, or if rows are missing.
// Run it with -help for the size of the course and the number of parallel
// checks.
package main
