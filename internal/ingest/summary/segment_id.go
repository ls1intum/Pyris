package summary

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/pythontext"
)

func segmentID(owner courseindex.Owner, page int) string {
	// weaviate.util.generate_uuid5 uses the repr of the ordered Python dict
	// under the DNS namespace. Keep the same IDs for segments from Python.
	name := fmt.Sprintf("{'base_url': %s, 'course_id': %d, 'lecture_id': %d, 'lecture_unit_id': %d, 'page_number': %d}",
		pythontext.Repr(owner.BaseURL), owner.CourseID, owner.LectureID, owner.UnitID, page)
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(name)).String()
}
