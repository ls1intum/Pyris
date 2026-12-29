package courseindex

// This file describes who owns a row.

import (
	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

// Owner identifies a lecture unit or an FAQ of an installation. It can be the
// key of a map.
type Owner struct {
	// BaseURL is the address of the installation as Artemis has sent it. Two
	// spellings are two installations.
	BaseURL  string
	CourseID int
	// LectureID is 0 for an FAQ.
	LectureID int
	// UnitID is the ID of the lecture unit or of the FAQ.
	UnitID int
	// IsFAQ keeps a lecture unit and an FAQ with the same number apart.
	IsFAQ bool
}

// UnitOwner returns the owner for a lecture unit of a request.
func UnitOwner(baseURL string, unit api.LectureUnitPageDTO) Owner {
	return Owner{BaseURL: baseURL, CourseID: unit.CourseId, LectureID: unit.LectureId, UnitID: unit.LectureUnitId}
}

// FAQOwner returns the owner for an FAQ of a request.
func FAQOwner(baseURL string, faq api.FaqDTO) Owner {
	return Owner{BaseURL: baseURL, CourseID: faq.CourseId, UnitID: faq.FaqId, IsFAQ: true}
}

// Filter compares the IDs, but not the installation. Use [Store.OwnerFilter] to
// include it.
func (owner Owner) Filter() vector.Filter {
	course := vector.Equal("course_id", owner.CourseID)
	if owner.IsFAQ {
		return vector.And(course, vector.Equal("faq_id", owner.UnitID))
	}
	return vector.And(course, vector.Equal("lecture_id", owner.LectureID), vector.Equal("lecture_unit_id", owner.UnitID))
}

// Properties returns the properties that every row of a lecture unit has. The
// caller adds the content to the map.
func (owner Owner) Properties() map[string]any {
	return map[string]any{
		"base_url": owner.BaseURL, "base_url_exact": owner.BaseURL,
		"course_id": owner.CourseID, "lecture_id": owner.LectureID, "lecture_unit_id": owner.UnitID,
	}
}
