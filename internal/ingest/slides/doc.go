// Package slides turns the PDF of a lecture unit into searchable text.
//
// [Preparer.Prepare] does this in these steps:
//
//   - Read the text of every page with MuPDF.
//   - Compare the stored rows with the PDF. If they are complete, nothing else
//     happens.
//   - Draw every page. A vision model describes it and reads the printed
//     number, and a language model merges the description with the text.
//   - Make the printed numbers consistent, see [reconcileDisplayNumbers].
//   - Cut the text into chunks of up to 512 characters and embed them.
//   - Rate the result without a model, see [assessPages].
//
// The result is a [Plan]. The package writes nothing. Package ingest stores the
// plan, and package summary continues with it. census uses [ParseChunkCounts].
//
// A slide has two numbers. The page number is its position in the PDF, starting
// at 1. The display number is printed on the slide, and it is -1 if there is
// none.
package slides
