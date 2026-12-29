package integration

// This file compares the ingestion of a lecture and everything that reads it.

import (
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"testing"
)

// lectureRoundtrip lets the Python service index a lecture and the Go service
// replace it. After each step, both services must be able to read the result,
// change it, hide a slide and answer a question from it. At the end, the Go
// service deletes the lecture.
func lectureRoundtrip(t *testing.T, artemis *fakeArtemis) {
	censusPath := "/courses/42/ingestion-census?base_url=" + url.QueryEscape(artemisURL)
	statePath := "/courses/42/lectures/11/lectureUnits/23/ingestion-state?base_url=" + url.QueryEscape(artemisURL)
	unit := object{"lectureUnitId": 23, "lectureId": 11, "courseId": 42,
		"courseName": "Algorithms", "lectureName": "Algorithms", "lectureUnitName": "Recursion",
		"lectureUnitLink": "https://example.test/lectures/23", "courseLanguage": "en",
		"attachmentVersion": 1, "pdfFile": lecturePDF()}
	var written, answered [][]string
	for i, server := range []string{reference, candidate} {
		bootID := waitUntilHealthy(t, server, true)["bootId"].(string)
		runID := fmt.Sprintf("lecture-%d", i)
		if i == 1 {
			unit["contentFingerprint"] = "v1:new"
			unit["attachmentVersion"] = 2
			unit["forceReingest"] = true
		}
		stream := artemis.expectRun(runID)
		artemis.mu.Lock()
		artemis.claims[bootID] = []object{{"settings": settings(runID), "pyrisLectureUnit": unit, "lectureUnitId": 23}}
		artemis.mu.Unlock()
		artemis.takeModelRequests()
		frames := waitForRun(t, stream, "webhooks/ingestion", "FINISHED")
		written = append(written, artemis.takeModelRequests())
		if len(frames) < 2 {
			t.Fatal("missing ingestion progress")
		}
		artemis.mu.Lock()
		heartbeats := slices.Clone(artemis.heartbeats[bootID])
		artemis.mu.Unlock()
		leased := false
		for _, heartbeat := range heartbeats {
			if !reflect.DeepEqual(heartbeat["activeRunIds"], heartbeat["activeJobTokens"]) {
				t.Fatal("legacy heartbeat field differs from activeRunIds")
			}
			if slices.Contains(heartbeat["activeRunIds"].([]any), any(runID)) {
				leased = true
			}
		}
		if !leased {
			t.Fatal("ingestion was never heartbeated")
		}
		for _, reader := range []string{reference, candidate} {
			if call(t, reader, statePath, "limited", nil, 200).(object)["state"] != "DONE" {
				t.Fatalf("lecture missing in %s", reader)
			}
			got := call(t, reader, censusPath, "limited", nil, 200).(object)
			rows := got["units"].([]any)
			if len(rows) != 1 {
				t.Fatalf("unexpected census: %v", got)
			}
			row := rows[0].(object)
			for field, want := range (object{"lectureUnitId": float64(23), "unitRowCount": float64(1), "generationCount": float64(1), "segmentCount": float64(1), "missingPageCount": float64(0), "truncated": false}) {
				if row[field] != want {
					t.Fatalf("unexpected %s after %s ingestion, %s census = %v", field, server, reader, row)
				}
			}
			if row["chunkCount"].(float64) < 1 || i == 1 && row["contentFingerprint"] != "v1:new" {
				t.Fatalf("incomplete content: %v", row)
			}
		}
		// A change of the names must not start a model or lose a row.
		call(t, server, "/webhooks/lectures/metadata", "limited", object{"baseUrl": artemisURL, "courseId": 42, "lectureId": 11, "lectureUnitId": 23, "courseName": "Algorithms", "lectureName": "Course notes", "lectureUnitName": "Recursion", "lectureUnitLink": "https://example.test/lectures/23"}, 202)
		call(t, server, "/webhooks/lectures/visibility", "limited", object{"baseUrl": artemisURL, "courseId": 42, "lectureId": 11, "lectureUnitId": 23, "slides": []object{{"slideNumber": 1, "hiddenUntil": "2099-01-01T00:00:00Z"}}}, 202)
		scope := object{"courseIds": []int{42}, "studentCourseIds": []int{42}, "now": "2026-01-01T00:00:00Z"}
		search := object{"query": "recursion", "artemisBaseUrl": artemisURL, "accessContext": scope}
		for _, reader := range []string{reference, candidate} {
			if got := call(t, reader, "/search/lectures", "limited", search, 200).([]any); len(got) != 0 {
				t.Fatal("hidden slide exposed to a student")
			}
		}
		call(t, server, "/webhooks/lectures/visibility", "limited", object{"baseUrl": artemisURL, "courseId": 42, "lectureId": 11, "lectureUnitId": 23, "slides": []object{{"slideNumber": 1}}}, 202)
		pythonHits := call(t, reference, "/search/lectures", "limited", search, 200).([]any)
		goHits := call(t, candidate, "/search/lectures", "limited", search, 200).([]any)
		if len(pythonHits) == 0 || len(goHits) == 0 {
			t.Fatalf("positive control failed: Python %d, Go %d hits", len(pythonHits), len(goHits))
		}
		requireEqual(t, pythonHits, goHits)
		t.Run(fmt.Sprintf("grounded-search-after-write-%d", i), func(t *testing.T) {
			var results []object
			for j, reader := range []string{reference, candidate} {
				answerRunID := fmt.Sprintf("answer-%d-%d", i, j)
				runSettings := settings(answerRunID)
				runSettings["streamResponse"] = true
				artemis.takeModelRequests()
				frames := runPipeline(t, artemis, reader, "global-search", answerRunID, object{"query": "explain recursion", "courseIds": []int{42}, "accessContext": scope, "settings": runSettings})
				answered = append(answered, artemis.takeModelRequests())
				result := summarizeRun(t, frames, "grounded-search")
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
			requireEqual(t, results[0], results[1])
			requireSameModelRequests(t, answered[2*i], answered[2*i+1])
		})
	}
	requireSameModelRequests(t, written[0], written[1])
	runPipeline(t, artemis, candidate, "lectures/delete", "delete-unit", object{"settings": settings("delete-unit"), "pyrisLectureUnits": []object{{"lectureUnitId": 23, "lectureId": 11, "courseId": 42}}})
	for _, reader := range []string{reference, candidate} {
		if call(t, reader, statePath, "limited", nil, 200).(object)["state"] != "NOT_STARTED" {
			t.Fatal("deleted lecture is still indexed")
		}
	}
}
