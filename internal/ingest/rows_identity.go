package ingest

import (
	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/vector"
)

type identity struct {
	baseURL                     string
	courseID, lectureID, unitID int
	faq                         bool
}

func lectureIdentity(baseURL string, unit api.LectureUnitPageDTO) identity {
	return identity{baseURL: baseURL, courseID: unit.CourseId, lectureID: unit.LectureId, unitID: unit.LectureUnitId}
}

func faqIdentity(baseURL string, faq api.FaqDTO) identity {
	return identity{baseURL: baseURL, courseID: faq.CourseId, unitID: faq.FaqId, faq: true}
}

func (id identity) filter() vector.Filter {
	course := vector.Equal("course_id", id.courseID)
	if id.faq {
		return vector.And(course, vector.Equal("faq_id", id.unitID))
	}
	return vector.And(course, vector.Equal("lecture_id", id.lectureID), vector.Equal("lecture_unit_id", id.unitID))
}

func (id identity) ownedProperties() map[string]any {
	return map[string]any{
		"base_url": id.baseURL, "base_url_exact": id.baseURL,
		"course_id": id.courseID, "lecture_id": id.lectureID, "lecture_unit_id": id.unitID,
	}
}
