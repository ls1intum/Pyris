package ingest

import (
	"fmt"

	"github.com/google/uuid"
)

func segmentUUID(key identity, page int) string {
	// weaviate.util.generate_uuid5 uses the repr of the ordered Python dict
	// under the DNS namespace. Keep the same IDs for segments from Python.
	name := fmt.Sprintf("{'base_url': %s, 'course_id': %d, 'lecture_id': %d, 'lecture_unit_id': %d, 'page_number': %d}",
		pythonString(key.baseURL), key.courseID, key.lectureID, key.unitID, page)
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(name)).String()
}
