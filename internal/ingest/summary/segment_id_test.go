package summary

// This file tests [segmentID].

import (
	"testing"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
)

// TestSegmentUUIDPythonCompatibility compares the IDs with those of the Python
// service. With other IDs, the old summaries would have to be deleted
// separately.
func TestSegmentUUIDPythonCompatibility(t *testing.T) {
	// weaviate.util.generate_uuid5 with the original ordered identity fields.
	cases := map[string]string{
		"https://artemis.example":               "0ba22313-9b58-50d6-92e7-5e534708e5a8",
		"https://artemis.example/L'Institut":    "eb8d33f4-71f2-547b-b5ad-4c7632a83216",
		"https://artemis.example/a'\"b\\\t\n\r": "aa9270d9-ad9a-5b75-bfc7-09e08d90390d",
		"https://ä.example/中文/🧑\u200d🎓\u00a0":   "5cd15e9d-1a6e-5b62-9b49-d39a2a7082a8",
	}
	for baseURL, want := range cases {
		got := segmentID(courseindex.Owner{BaseURL: baseURL, CourseID: 2147483648, LectureID: 7, UnitID: 123}, -1)
		if got != want {
			t.Errorf("segment UUID for %q = %s, want %s", baseURL, got, want)
		}
	}
}
