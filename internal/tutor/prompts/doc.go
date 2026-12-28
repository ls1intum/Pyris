// Package prompts contains the instructions for the models in tutor.
//
// The files *.gotmpl are templates, and [Render] fills them.
// tool-descriptions.json contains the descriptions of all tools, see
// [ToolDescription]. Both are part of the binary, so a change needs a new
// build.
//
// The model reads every character, and providers reuse the beginning of a
// request if it is the same as before. An accidental change of a space can
// therefore change answers and cost. testdata/prompt-parity.json contains the
// checksums of the expected results.
//
// The prompts for the global search and for the ingestion are in the packages
// that use them.
package prompts
