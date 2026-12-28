package courseindex

import (
	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

type Owner struct {
	BaseURL   string
	CourseID  int
	LectureID int
	UnitID    int
	IsFAQ     bool
}

func UnitOwner(baseURL string, unit api.LectureUnitPageDTO) Owner {
	return Owner{BaseURL: baseURL, CourseID: unit.CourseId, LectureID: unit.LectureId, UnitID: unit.LectureUnitId}
}

func FAQOwner(baseURL string, faq api.FaqDTO) Owner {
	return Owner{BaseURL: baseURL, CourseID: faq.CourseId, UnitID: faq.FaqId, IsFAQ: true}
}

func (owner Owner) Filter() vector.Filter {
	course := vector.Equal("course_id", owner.CourseID)
	if owner.IsFAQ {
		return vector.And(course, vector.Equal("faq_id", owner.UnitID))
	}
	return vector.And(course, vector.Equal("lecture_id", owner.LectureID), vector.Equal("lecture_unit_id", owner.UnitID))
}

func (owner Owner) Properties() map[string]any {
	return map[string]any{
		"base_url": owner.BaseURL, "base_url_exact": owner.BaseURL,
		"course_id": owner.CourseID, "lecture_id": owner.LectureID, "lecture_unit_id": owner.UnitID,
	}
}
