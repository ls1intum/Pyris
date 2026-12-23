package main

import (
	"github.com/ls1intum/Pyris/internal/vector"
	"testing"
)

func TestFixture(t *testing.T) {
	data := options{units: 2, pages: 3, chunks: 2, videos: 3, rows: 7, dimension: 4}.fixture()
	for class, count := range map[string]int{vector.LectureUnits: 2, vector.Lectures: 12, vector.LectureUnitSegments: 6, vector.LectureTranscriptions: 7} {
		if len(data[class]) != count {
			t.Errorf("%s count %d", class, len(data[class]))
		}
		for _, row := range data[class] {
			if row.Properties["course_id"] != course || row.Properties["base_url_exact"] != base || len(row.Vector) != 4 {
				t.Error("wrong benchmark scope")
			}
		}
	}
}
