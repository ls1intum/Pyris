package main

// This file tests the artificial rows.

import (
	"github.com/ls1intum/Pyris/internal/vector"
	"testing"
)

// TestFixture makes sure that the rows have the requested number and belong to
// the artificial course. The command would otherwise measure something else or
// delete foreign rows.
func TestFixture(t *testing.T) {
	rows := options{pdfUnits: 2, pagesPerUnit: 3, chunksPerPage: 2, videoUnits: 3, transcriptRows: 7, vectorDimension: 4}.syntheticRows()
	for collection, count := range map[string]int{vector.LectureUnits: 2, vector.Lectures: 12, vector.LectureUnitSegments: 6, vector.LectureTranscriptions: 7} {
		if len(rows[collection]) != count {
			t.Errorf("%s count %d", collection, len(rows[collection]))
		}
		for _, row := range rows[collection] {
			if row.Properties["course_id"] != courseID || row.Properties["base_url_exact"] != baseURL || len(row.Vector) != 4 {
				t.Error("wrong benchmark scope")
			}
		}
	}
}
