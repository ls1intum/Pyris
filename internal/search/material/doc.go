// Package material describes course content as the search returns it, and who
// may see it.
//
// It turns rows of the vector database into [Passage] and [FAQ] values, and it
// contains the rules that decide whether a student may see a row. It does not
// query the database. The package search does that, and tutor uses the results.
//
// # Identity
//
// Lecture and unit IDs are only unique within one Artemis installation. A row
// therefore belongs to a [UnitKey], which contains the address of the
// installation as well. Always compare the whole key.
//
// # Two numbers for a slide
//
// PageNumber is the position of a slide in the file, starting at 1. Artemis
// uses it to open the slide. DisplayPageNumber is the number printed on the
// slide, which the user sees. They differ in most files, because title slides
// have no number. Rows of a video use the printed number as their page number,
// because it was read from the picture. The page number -1 stands for a video
// without slides.
package material
