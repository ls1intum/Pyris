package integration

import (
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"testing"
)

// Both servers talk to the same Weaviate collections. A code rollback has
// to leave Python able to read everything Go has just written.
func lectureRoundtrip(t *testing.T, f *fixture) {
	census := "/courses/42/ingestion-census?base_url=" + url.QueryEscape(base)
	state := "/courses/42/lectures/11/lectureUnits/23/ingestion-state?base_url=" + url.QueryEscape(base)
	unit := object{"lectureUnitId": 23, "lectureId": 11, "courseId": 42,
		"courseName": "Algorithms", "lectureName": "Algorithms", "lectureUnitName": "Recursion",
		"lectureUnitLink": "https://example.test/lectures/23", "courseLanguage": "en",
		"attachmentVersion": 1, "pdfFile": lecturePDF()}
	var written, answered [][]string
	for i, server := range []string{reference, candidate} {
		boot := health(t, server, true)["bootId"].(string)
		id := fmt.Sprintf("lecture-%d", i)
		if i == 1 {
			unit["contentFingerprint"] = "v1:new"
			unit["attachmentVersion"] = 2
			unit["forceReingest"] = true
		}
		stream := f.register(id)
		f.mu.Lock()
		f.claims[boot] = []object{{"settings": settings(id), "pyrisLectureUnit": unit, "lectureUnitId": 23}}
		f.mu.Unlock()
		f.takeRequests()
		frames := waitForRun(t, stream, "webhooks/ingestion", "FINISHED")
		written = append(written, f.takeRequests())
		if len(frames) < 2 {
			t.Fatal("missing ingestion progress")
		}
		f.mu.Lock()
		heartbeat := slices.Clone(f.beats[boot])
		f.mu.Unlock()
		leased := false
		for _, beat := range heartbeat {
			if !reflect.DeepEqual(beat["activeRunIds"], beat["activeJobTokens"]) {
				t.Fatal("legacy heartbeat field differs from activeRunIds")
			}
			if slices.Contains(beat["activeRunIds"].([]any), any(id)) {
				leased = true
			}
		}
		if !leased {
			t.Fatal("ingestion was never heartbeated")
		}
		for _, reader := range []string{reference, candidate} {
			if request(t, reader, state, "limited", nil, 200).(object)["state"] != "DONE" {
				t.Fatalf("lecture missing in %s", reader)
			}
			got := request(t, reader, census, "limited", nil, 200).(object)
			rows := got["units"].([]any)
			if len(rows) != 1 {
				t.Fatalf("unexpected census: %v", got)
			}
			row := rows[0].(object)
			for k, v := range (object{"lectureUnitId": float64(23), "unitRowCount": float64(1), "generationCount": float64(1), "segmentCount": float64(1), "missingPageCount": float64(0), "truncated": false}) {
				if row[k] != v {
					t.Fatalf("unexpected %s after %s ingestion, %s census = %v", k, server, reader, row)
				}
			}
			if row["chunkCount"].(float64) < 1 || i == 1 && row["contentFingerprint"] != "v1:new" {
				t.Fatalf("incomplete content: %v", row)
			}
		}
		// A metadata-only edit must not start a fresh model pipeline or lose rows.
		request(t, server, "/webhooks/lectures/metadata", "limited", object{"baseUrl": base, "courseId": 42, "lectureId": 11, "lectureUnitId": 23, "courseName": "Algorithms", "lectureName": "Course notes", "lectureUnitName": "Recursion", "lectureUnitLink": "https://example.test/lectures/23"}, 202)
		request(t, server, "/webhooks/lectures/visibility", "limited", object{"baseUrl": base, "courseId": 42, "lectureId": 11, "lectureUnitId": 23, "slides": []object{{"slideNumber": 1, "hiddenUntil": "2099-01-01T00:00:00Z"}}}, 202)
		scope := object{"courseIds": []int{42}, "studentCourseIds": []int{42}, "now": "2026-01-01T00:00:00Z"}
		search := object{"query": "recursion", "artemisBaseUrl": base, "accessContext": scope}
		for _, reader := range []string{reference, candidate} {
			if got := request(t, reader, "/search/lectures", "limited", search, 200).([]any); len(got) != 0 {
				t.Fatal("hidden slide exposed to a student")
			}
		}
		request(t, server, "/webhooks/lectures/visibility", "limited", object{"baseUrl": base, "courseId": 42, "lectureId": 11, "lectureUnitId": 23, "slides": []object{{"slideNumber": 1}}}, 202)
		py := request(t, reference, "/search/lectures", "limited", search, 200).([]any)
		goResult := request(t, candidate, "/search/lectures", "limited", search, 200).([]any)
		if len(py) == 0 || len(goResult) == 0 {
			t.Fatalf("positive control failed: Python %d, Go %d hits", len(py), len(goResult))
		}
		compare(t, py, goResult)
		t.Run(fmt.Sprintf("grounded-search-after-write-%d", i), func(t *testing.T) {
			var results []object
			for j, reader := range []string{reference, candidate} {
				runID := fmt.Sprintf("answer-%d-%d", i, j)
				cfg := settings(runID)
				cfg["streamResponse"] = true
				f.takeRequests()
				frames := submit(t, f, reader, "global-search", runID, object{"query": "explain recursion", "courseIds": []int{42}, "accessContext": scope, "settings": cfg})
				answered = append(answered, f.takeRequests())
				result := transcript(t, frames, "grounded-search")
				if result["answer"] != "The base case stops recursion.[1]" || result["sources"] == nil || len(result["billing"].([]string)) == 0 {
					t.Fatalf("answer, citation or charge missing for %s: %v", reader, result)
				}
				var stages []string
				var streamed bool
				for _, frame := range frames {
					if stage, ok := frame["stage"].(string); ok {
						stages = append(stages, stage)
					}
					if frame["partialSeq"] != nil {
						streamed = true
					}
				}
				if !streamed || !slices.Contains(stages, "found") || !slices.Contains(stages, "generating") {
					t.Fatalf("incomplete search progress: streamed=%t stages=%v", streamed, stages)
				}
				result["stages"] = stages
				results = append(results, result)
			}
			compare(t, results[0], results[1])
			compareRequests(t, answered[2*i], answered[2*i+1])
		})
	}
	compareRequests(t, written[0], written[1])
	submit(t, f, candidate, "lectures/delete", "delete-unit", object{"settings": settings("delete-unit"), "pyrisLectureUnits": []object{{"lectureUnitId": 23, "lectureId": 11, "courseId": 42}}})
	for _, reader := range []string{reference, candidate} {
		if request(t, reader, state, "limited", nil, 200).(object)["state"] != "NOT_STARTED" {
			t.Fatal("deleted lecture is still indexed")
		}
	}
}
