package summary

// This file calculates the ID of a row.

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

// segmentID returns the ID for the summary of a page. It is always the same, so
// a new summary takes the place of the old one.
//
// The Python service has calculated the IDs from the text form of a Python
// dictionary. The name has the same form, so its rows are replaced as well.
func segmentID(owner courseindex.Owner, page int) string {
	// This is what generate_uuid5 of the Python client for Weaviate does.
	name := fmt.Sprintf("{'base_url': %s, 'course_id': %d, 'lecture_id': %d, 'lecture_unit_id': %d, 'page_number': %d}",
		pythontext.Repr(owner.BaseURL), owner.CourseID, owner.LectureID, owner.UnitID, page)
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(name)).String()
}
