package courseindex

import (
	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

type Owner struct {
	BaseURL                     string
	CourseID, LectureID, UnitID int
	IsFAQ                       bool
}

func UnitOwner(baseURL string, unit api.LectureUnitPageDTO) Owner {
	return Owner{BaseURL: baseURL, CourseID: unit.CourseId, LectureID: unit.LectureId, UnitID: unit.LectureUnitId}
}

func FAQOwner(baseURL string, faq api.FaqDTO) Owner {
	return Owner{BaseURL: baseURL, CourseID: faq.CourseId, UnitID: faq.FaqId, IsFAQ: true}
}

func (id Owner) Filter() vector.Filter {
	course := vector.Equal("course_id", id.CourseID)
	if id.IsFAQ {
		return vector.And(course, vector.Equal("faq_id", id.UnitID))
	}
	return vector.And(course, vector.Equal("lecture_id", id.LectureID), vector.Equal("lecture_unit_id", id.UnitID))
}

func (id Owner) Properties() map[string]any {
	return map[string]any{
		"base_url": id.BaseURL, "base_url_exact": id.BaseURL,
		"course_id": id.CourseID, "lecture_id": id.LectureID, "lecture_unit_id": id.UnitID,
	}
}
