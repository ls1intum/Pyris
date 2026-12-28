// Package pythontext writes and splits text as Python does. [Float] and
// [DateTime] name the values for which the result is different.
//
// Pyris was a Python service before. Three things still depend on the text that
// Python produced:
//
//   - Prompts. The model providers cache the beginning of a prompt, and the
//     prompt tests compare hashes that were captured from the Python service. A
//     date or a number in another notation changes both.
//   - Object IDs of slide summaries in the vector database. They are a hash
//     over the notation that Python uses for a dictionary, see the package
//     ingest/summary.
//   - Limits. Python counts characters, where Go counts bytes.
//
// The package contains only conversions without state. It knows nothing about
// prompts or the database. Use it when the result has to match text from the
// Python service, and use the standard library for everything else.
//
// It imports nothing from this module. The packages search, ingest and tutor
// use it.
package pythontext
