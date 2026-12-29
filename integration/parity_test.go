package integration

// This file contains the comparison of all routes and pipelines, and the
// helpers for it.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The addresses of the two services.
const (
	// reference is the Python service.
	reference = "http://reference:8000/api/v1"
	// candidate is the Go service.
	candidate = "http://candidate:8000/api/v1"
)

// client calls the two services.
var client = &http.Client{Timeout: 20 * time.Second}

// call sends a request, checks the status and returns the decoded JSON. It
// sends a POST if there is a body, otherwise a GET.
func call(t *testing.T, server, route, token string, body object, expected int) any {
	t.Helper()
	method := "GET"
	var payload []byte
	if body != nil {
		method = "POST"
		payload, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, server+route, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != expected {
		t.Fatalf("%s%s returned %d, want %d: %.300s", server, route, resp.StatusCode, expected, answer)
	}
	var value any
	if err := json.Unmarshal(answer, &value); err != nil {
		t.Fatalf("invalid JSON returned by %s%s: %v", server, route, err)
	}
	return value
}

// requireEqual fails the test if the two values differ.
func requireEqual(t *testing.T, fromPython, fromGo any) {
	t.Helper()
	if !reflect.DeepEqual(fromPython, fromGo) {
		pythonJSON, _ := json.Marshal(fromPython)
		goJSON, _ := json.Marshal(fromGo)
		t.Fatalf("Python and Go differ: %.1000s vs %.1000s", pythonJSON, goJSON)
	}
}

// waitUntilHealthy waits until a service and its database are ready and returns
// the health response. If announce is true, the request also announces
// [fakeArtemis], and the service starts to ask it for lectures.
func waitUntilHealthy(t *testing.T, server string, announce bool) object {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", server+"/health/", nil)
		req.Header.Set("Authorization", "limited")
		if announce {
			req.Header.Set("X-Artemis-Base-Url", artemisURL)
		}
		resp, err := client.Do(req)
		if err == nil {
			var value object
			err = json.NewDecoder(resp.Body).Decode(&value)
			_ = resp.Body.Close()
			if err == nil && resp.StatusCode == 200 && value["isHealthy"] == true {
				database := value["modules"].(object)["Weaviate Vector Database"].(object)
				if database["status"] == "UP" {
					return value
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("service or Weaviate not ready at %s", server)
	return nil
}

// settings returns the settings of a run: its ID, its credential and the
// address for callbacks.
func settings(runID string) object {
	return object{"runId": runID, "authenticationToken": runID + "-token", "artemisBaseUrl": artemisURL}
}

// waitForRun collects the callbacks of a run until it ends, and fails the test
// if it does not end with wantState. route is the expected part of the callback
// address.
func waitForRun(t *testing.T, received <-chan object, route string, wantState string) []object {
	t.Helper()
	deadline := time.After(45 * time.Second)
	var frames []object
	for {
		select {
		case frame := <-received:
			if !strings.HasPrefix(frame["_path"].(string), "/api/iris/internal/"+route+"/runs/") {
				t.Fatalf("wrong callback: %s", frame["_path"])
			}
			delete(frame, "_path")
			frames = append(frames, frame)
			if frame["runState"] == "RUNNING" {
				continue
			}
			if frame["runState"] != wantState {
				t.Fatalf("expected %s, got %v (error %v)", wantState, frame["runState"], frame["error"])
			}
			return frames
		case <-deadline:
			t.Fatalf("timed out waiting for %s after %d frames", route, len(frames))
		}
	}
}

// runPipeline starts a run and returns its callbacks after it has finished
// successfully.
func runPipeline(t *testing.T, artemis *fakeArtemis, server, route, runID string, body object) []object {
	t.Helper()
	frames := artemis.expectRun(runID)
	var endpoint string
	switch route {
	case "faqs/ingest", "faqs/delete", "lectures/delete":
		endpoint = "/webhooks/" + route
	default:
		endpoint = "/pipelines/" + route + "/run"
	}
	result := call(t, server, endpoint, "limited", body, 202)
	if result != nil {
		t.Fatal("202 must return JSON null")
	}
	return waitForRun(t, frames, callbackPath(route), "FINISHED")
}

// callbackPath returns the part of the callback address that belongs to a
// route.
func callbackPath(route string) string {
	if strings.HasPrefix(route, "faqs/") {
		return "webhooks/ingestion/faqs"
	}
	if route == "lectures/delete" {
		return "webhooks/ingestion"
	}
	return "pipelines/" + route
}

// TestParity runs all comparisons. They share one database and depend on their
// order, therefore they are parts of one test.
func TestParity(t *testing.T) {
	if os.Getenv("PYRIS_PARITY") != "true" {
		t.Skip("run with integration/compose.yml")
	}
	artemis := startFakeArtemis(t)
	python, golang := waitUntilHealthy(t, reference, false), waitUntilHealthy(t, candidate, false)
	if python["bootId"] == golang["bootId"] || golang["bootId"] != waitUntilHealthy(t, candidate, false)["bootId"] {
		t.Fatal("boot id must be unique and stable")
	}
	delete(python, "bootId")
	delete(golang, "bootId")
	requireEqual(t, python, golang)

	for _, feature := range []string{"CHAT", "COMPETENCY_GENERATION", "INCONSISTENCY_CHECK", "TUTOR_SUGGESTION", "REWRITING", "LECTURE_INGESTION", "FAQ_INGESTION", "AUTONOMOUS_TUTOR", "STRUGGLE_INTERVENTION"} {
		t.Run("variants/"+feature, func(t *testing.T) {
			path := "/pipelines/" + feature + "/variants"
			expected := call(t, reference, path, "limited", nil, 200)
			if len(expected.([]any)) == 0 {
				t.Fatal("empty reference variants")
			}
			requireEqual(t, expected, call(t, candidate, path, "limited", nil, 200))
		})
	}

	for _, tc := range []struct {
		name, route, key string
		body             object
		status           int
	}{
		{"missing-key", "/health/", "", nil, 401},
		{"unknown-key", "/health/", "invalid", nil, 403},
		{"instance-scope", "/faq-census?base_url=https%3A%2F%2Fother.test", "limited", nil, 403},
		{"unknown-feature", "/pipelines/OTHER/variants", "limited", nil, 400},
		{"missing-unit-metadata", "/webhooks/lectures/metadata", "limited", object{"courseId": 1, "lectureId": 2, "lectureUnitId": 3, "baseUrl": artemisURL}, 404},
		{"missing-unit-visibility", "/webhooks/lectures/visibility", "limited", object{"courseId": 1, "lectureId": 2, "lectureUnitId": 3, "baseUrl": artemisURL}, 404},
		{"empty-search", "/search/lectures", "limited", object{"query": "recursion", "artemisBaseUrl": artemisURL, "accessContext": object{"courseIds": []int{}}}, 200},
		{"search-with-model-selection", "/search/lectures", "limited", object{"query": "recursion", "artemisBaseUrl": artemisURL, "selection": "LOCAL_AI", "accessContext": object{"courseIds": []int{}}}, 200},
		{"unknown-variant", "/pipelines/chat/run", "limited", object{"settings": object{"authenticationToken": "only-for-validation", "artemisBaseUrl": artemisURL, "variant": "bad"}, "chatMode": "COURSE_CHAT", "user": object{"id": 10}, "course": object{"id": 1}}, 400},
		{"legacy-alias", "/search/lectures", "limited", object{"query": "recursion", "artemis_base_url": artemisURL, "limit": "3", "unknown": true, "course_ids": []int{}}, 200},
		{"missing-base", "/faq-census", "limited", nil, 422},
		{"bad-id", "/courses/x/ingestion-census?base_url=http%3A%2F%2Fparity%3A19091", "limited", nil, 422},
		{"blank-query", "/search/lectures", "limited", object{"artemisBaseUrl": artemisURL, "query": "   "}, 422},
		{"null-limit", "/search/lectures", "limited", object{"artemisBaseUrl": artemisURL, "query": "recursion", "limit": nil}, 422},
		{"legacy-name-disabled", "/pipelines/chat/run", "limited", object{"settings": object{"artemis_base_url": artemisURL, "authenticationToken": "only-for-validation"}, "user": object{"id": 7}, "course": object{"id": 1}, "chatMode": "COURSE_CHAT"}, 422},
		{"invalid-query", "/search/lectures", "limited", object{"artemisBaseUrl": artemisURL, "limit": 21, "query": "recursion"}, 422},
		{"secret-redaction", "/pipelines/chat/run", "limited", object{"settings": object{"authenticationToken": "only-for-validation", "artemisBaseUrl": artemisURL}}, 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pythonAnswer := call(t, reference, tc.route, tc.key, tc.body, tc.status)
			goAnswer := call(t, candidate, tc.route, tc.key, tc.body, tc.status)
			if tc.status == 422 {
				var locations [][]string
				for _, answer := range []any{pythonAnswer, goAnswer} {
					envelope := answer.(object)
					if data, exists := envelope["data"]; !exists || envelope["status_code"] != float64(10422) || data != nil || !strings.Contains(envelope["message"].(string), ".") ||
						strings.Contains(fmt.Sprint(answer), "only-for-validation") {
						t.Fatalf("wrong validation envelope %v", envelope)
					}
					var paths []string
					for _, problem := range strings.Split(envelope["message"].(string), "; ") {
						field, _, _ := strings.Cut(problem, ":")
						paths = append(paths, field)
					}
					slices.Sort(paths)
					locations = append(locations, slices.Compact(paths))
				}
				requireEqual(t, locations[0], locations[1])
				return
			}
			requireEqual(t, pythonAnswer, goAnswer)
		})
	}

	t.Run("method-and-slash-handling", func(t *testing.T) {
		direct := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		for _, tc := range []struct {
			method, path string
			code         int
		}{
			{"GET", "/health?probe=1", 307}, {"POST", "/pipelines/chat/run/?event=X", 307}, {"GET", "/health//", 404},
			{"GET", "/faq-census/", 307}, {"PATCH", "/unknown", 404}, {"HEAD", "/health/", 405}, {"GET", "/search/lectures", 405},
		} {
			var results []string
			for _, server := range []string{reference, candidate} {
				req, err := http.NewRequestWithContext(t.Context(), tc.method, server+tc.path, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "limited")
				res, err := direct.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != tc.code {
					t.Fatalf("%s %s: %d, want %d", tc.method, req.URL, res.StatusCode, tc.code)
				}
				location, err := url.Parse(res.Header.Get("Location"))
				if err != nil {
					t.Fatal(err)
				}
				results = append(results, location.RequestURI()+"|"+res.Header.Get("Allow"))
			}
			requireEqual(t, results[0], results[1])
		}
	})
	t.Run("api-surface", func(t *testing.T) {
		spec := func(server string) object {
			return call(t, strings.TrimSuffix(server, "/api/v1"), "/openapi.json", "", nil, 200).(object)["paths"].(object)
		}
		before, after := spec(reference), spec(candidate)
		for path, operations := range before {
			for method := range operations.(object) {
				entry, ok := after[path].(object)
				if !ok || entry[method] == nil {
					t.Errorf("missing %s %s", method, path)
				}
			}
		}
		if len(before) != 19 || len(after) != 20 {
			t.Fatalf("unexpected operation counts %d, %d", len(before), len(after))
		}
	})

	t.Run("pipelines", func(t *testing.T) {
		for _, name := range []string{"chat", "competency-extraction", "rewriting", "inconsistency-check", "global-search", "autonomous-tutor", "struggle-intervention", "tutor-suggestion"} {
			t.Run(name, func(t *testing.T) {
				var results []object
				var requests [][]string
				for _, server := range []string{reference, candidate} {
					runID := name + fmt.Sprint(len(results))
					body := pipelineRequest(name, runID)
					artemis.takeModelRequests()
					frames := runPipeline(t, artemis, server, name, runID, body)
					requests = append(requests, artemis.takeModelRequests())
					results = append(results, summarizeRun(t, frames, name))
				}
				requireEqual(t, results[0], results[1])
				if name != "global-search" { // It finds nothing and asks no model.
					requireSameModelRequests(t, requests[0], requests[1])
				}
			})
		}
	})
	t.Run("follow-ups", func(t *testing.T) { followUps(t, artemis) })
	t.Run("legacy-callback-without-run-id", func(t *testing.T) {
		var results []object
		for i, server := range []string{reference, candidate} {
			runID := fmt.Sprintf("legacy-%d", i)
			runRequest := pipelineRequest("chat", runID)
			runSettings := runRequest["settings"].(object)
			delete(runSettings, "runId")
			runSettings["authenticationToken"] = runID
			frames := runPipeline(t, artemis, server, "chat", runID, runRequest)
			results = append(results, summarizeRun(t, frames, "chat"))
		}
		requireEqual(t, results[0], results[1])
	})
	t.Run("tutor-without-chat-mode", func(t *testing.T) {
		runID := "tutor-without-mode"
		runRequest := pipelineRequest("tutor-suggestion", runID)
		delete(runRequest, "chatMode")
		call(t, reference, "/pipelines/tutor-suggestion/run", "limited", runRequest, 422)
		frames := runPipeline(t, artemis, candidate, "tutor-suggestion", runID, runRequest)
		if frames[len(frames)-1]["artifact"] != "Ask for a base case." {
			t.Fatal("missing tutor suggestion")
		}
	})
	t.Run("faq-upgrade-rollback", func(t *testing.T) { faqRoundtrip(t, artemis) })
	t.Run("lecture-upgrade-rollback", func(t *testing.T) { lectureRoundtrip(t, artemis) })
}

// pipelineRequest returns a small valid request for a pipeline.
func pipelineRequest(name, runID string) object {
	runSettings := settings(runID)
	body := object{"settings": runSettings}
	switch name {
	case "chat", "tutor-suggestion", "autonomous-tutor":
		body["user"] = object{"id": 7, "langKey": "en"}
		body["course"] = object{"id": 42, "name": "Algorithms"}
		if name != "autonomous-tutor" {
			body["chatMode"] = "COURSE_CHAT"
			body["chatHistory"] = []object{{"id": 1, "sender": "USER", "contents": []object{{"textContent": "How does recursion stop?"}}}}
		}
		if name != "chat" {
			body["post"] = object{"id": 5, "userID": 8, "content": "What is recursion?"}
		} else {
			runSettings["streamResponse"] = true
		}
	case "competency-extraction", "rewriting", "inconsistency-check":
		body = object{"execution": object{"settings": runSettings}}
		switch name {
		case "competency-extraction":
			body["courseDescription"] = "Recursive functions and their base cases."
			body["taxonomyOptions"] = []string{"UNDERSTAND"}
		case "rewriting":
			runSettings["variant"] = "problem_statement"
			body["toBeRewritten"] = "Explain recursion."
			body["courseId"] = 42
		case "inconsistency-check":
			body["exercise"] = object{"id": 3, "problemStatement": "Implement recursion.", "templateRepository": object{"main.go": "package main"}, "solutionRepository": object{"main.go": "package main"}}
		}
	case "global-search":
		body["query"] = "Lecture 4"
		body["searchesNothing"] = true
	case "struggle-intervention":
		body["struggleSignal"] = object{"alert": object{"tSessionS": 120, "primaryBoundary": "FM", "boundaryTypes": []string{"FM"}, "severity": 0.5, "path": "armed", "inWarmup": false, "inGrace": false}, "trajectory": []object{{"t": 1, "s": 0.2}}, "sessionSeconds": 120}
	}
	return body
}

// summarizeRun returns what a run has produced: the results that Artemis stores
// and the billed tokens. The number of activities and drafts depends on the
// timing and is not compared. Their order is checked here.
func summarizeRun(t *testing.T, frames []object, name string) object {
	t.Helper()
	result := object{}
	var billing []string
	var lastSequence float64
	for _, frame := range frames {
		if sequence, ok := frame["partialSeq"].(float64); ok {
			if sequence <= lastSequence {
				t.Fatal("non-monotone stream sequence")
			}
			lastSequence = sequence
		}
		for _, key := range []string{"result", "final", "sessionTitle", "suggestions", "action", "confidence", "rationale", "artifact", "answer", "sources", "entitySources", "citationSourceTypes"} {
			value := frame[key]
			if value != nil && !reflect.DeepEqual(value, []any{}) && value != "" {
				result[key] = value
			}
		}
		if tokens, ok := frame["tokens"].([]any); ok {
			for _, token := range tokens {
				encoded, _ := json.Marshal(token)
				billing = append(billing, string(encoded))
			}
		}
	}
	if name == "chat" && (lastSequence == 0 || result["final"] != true || result["result"] != "Recursion needs a base case." || result["sessionTitle"] != "Recursion basics") {
		t.Fatalf("invalid chat transcript %+v, last partial %.0f", result, lastSequence)
	}
	if name == "competency-extraction" && result["result"] == nil {
		t.Fatal("expected a competency")
	}
	if name == "global-search" && (len(frames) != 1 || result["answer"] != nil) {
		t.Fatalf("navigation triggered answer generation: %+v", result)
	}
	slices.Sort(billing)
	result["billing"] = billing
	return result
}

// faqRoundtrip lets the Python service store an FAQ and the Go service replace
// it. Both must report the same content each time. A failed update must keep
// the old FAQ, and another installation must not see it.
func faqRoundtrip(t *testing.T, artemis *fakeArtemis) {
	censusPath := "/faq-census?base_url=" + url.QueryEscape(artemisURL)
	statePath := "/courses/42/faqs/17/ingestion-state?base_url=" + url.QueryEscape(artemisURL)
	faq := object{"faqId": 17, "courseId": 42, "questionTitle": "What is recursion?", "questionAnswer": "A self-call.", "contentFingerprint": "v1:old"}
	call(t, reference, statePath, "limited", nil, 404)
	for i, server := range []string{reference, candidate} {
		runID := fmt.Sprintf("faq-%d", i)
		if i == 1 {
			faq["contentFingerprint"] = "v1:new"
		}
		runPipeline(t, artemis, server, "faqs/ingest", runID, object{"settings": settings(runID), "pyrisFaqWebhookDTO": faq})
		pythonCensus := call(t, reference, censusPath, "limited", nil, 200)
		goCensus := call(t, candidate, censusPath, "limited", nil, 200)
		requireEqual(t, pythonCensus, goCensus)
		entries := pythonCensus.(object)["faqs"].([]any)
		if len(entries) != 1 || entries[0].(object)["ownedRowCount"] != float64(1) || entries[0].(object)["ownedFingerprint"] != faq["contentFingerprint"] {
			t.Fatalf("invalid FAQ census %v", pythonCensus)
		}
		legacyState := strings.Replace(statePath, url.QueryEscape(artemisURL), url.QueryEscape(url.QueryEscape(artemisURL)), 1)
		if call(t, candidate, legacyState, "limited", nil, 200).(object)["state"] != "DONE" {
			t.Fatal("previous Artemis encoding lost the FAQ owner")
		}
		if call(t, candidate, statePath, "limited", nil, 200).(object)["state"] != "DONE" {
			t.Fatal("missing FAQ state")
		}
	}
	// A provider rejection must not delete the previous good FAQ.
	rejectedRunID := "faq-reject"
	frames := artemis.expectRun(rejectedRunID)
	faq["questionTitle"] = "EMBEDDING_REJECTED"
	call(t, candidate, "/webhooks/faqs/ingest", "limited", object{"settings": settings(rejectedRunID), "pyrisFaqWebhookDTO": faq}, 202)
	waitForRun(t, frames, "webhooks/ingestion/faqs", "FAILED")
	if call(t, candidate, statePath, "limited", nil, 200).(object)["state"] != "DONE" {
		t.Fatal("failed embedding discarded the previous FAQ")
	}
	if call(t, candidate, strings.Replace(statePath, url.QueryEscape(artemisURL), url.QueryEscape("http://other.test"), 1), "fixture", nil, 200).(object)["state"] != "NOT_STARTED" {
		t.Fatal("FAQ leaked across installations")
	}
	runPipeline(t, artemis, candidate, "faqs/delete", "faq-delete", object{"settings": settings("faq-delete"), "pyrisFaqWebhookDTO": object{"courseId": 42, "faqId": 17}})
	if len(call(t, reference, censusPath, "limited", nil, 200).(object)["faqs"].([]any)) != 0 {
		t.Fatal("FAQ survived deletion")
	}
}
