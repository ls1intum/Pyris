package integration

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

const (
	reference = "http://reference:8000/api/v1"
	candidate = "http://candidate:8000/api/v1"
)

var client = &http.Client{Timeout: 20 * time.Second}

func request(t *testing.T, server, route, token string, body object, expected int) any {
	t.Helper()
	method := "GET"
	var data []byte
	if body != nil {
		method = "POST"
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, server+route, bytes.NewReader(data))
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
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != expected {
		t.Fatalf("%s%s returned %d, want %d: %.300s", server, route, resp.StatusCode, expected, b)
	}
	var value any
	if err := json.Unmarshal(b, &value); err != nil {
		t.Fatalf("invalid JSON returned by %s%s: %v", server, route, err)
	}
	return value
}

func compare(t *testing.T, left, right any) {
	t.Helper()
	if !reflect.DeepEqual(left, right) {
		a, _ := json.Marshal(left)
		b, _ := json.Marshal(right)
		t.Fatalf("Python and Go differ: %.1000s vs %.1000s", a, b)
	}
}

func health(t *testing.T, server string, announce bool) object {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", server+"/health/", nil)
		req.Header.Set("Authorization", "limited")
		if announce {
			req.Header.Set("X-Artemis-Base-Url", base)
		}
		resp, err := client.Do(req)
		if err == nil {
			var value object
			err = json.NewDecoder(resp.Body).Decode(&value)
			_ = resp.Body.Close()
			if err == nil && resp.StatusCode == 200 && value["isHealthy"] == true {
				db := value["modules"].(object)["Weaviate Vector Database"].(object)
				if db["status"] == "UP" {
					return value
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("service or Weaviate not ready at %s", server)
	return nil
}

func settings(id string) object {
	return object{"runId": id, "authenticationToken": id + "-token", "artemisBaseUrl": base}
}

func waitForRun(t *testing.T, ch <-chan object, route string, wantState string) []object {
	t.Helper()
	deadline := time.After(45 * time.Second)
	var frames []object
	for {
		select {
		case frame := <-ch:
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

func submit(t *testing.T, f *fixture, server, route, id string, body object) []object {
	t.Helper()
	ch := f.register(id)
	var endpoint string
	switch route {
	case "faqs/ingest", "faqs/delete", "lectures/delete":
		endpoint = "/webhooks/" + route
	default:
		endpoint = "/pipelines/" + route + "/run"
	}
	result := request(t, server, endpoint, "limited", body, 202)
	if result != nil {
		t.Fatal("202 must return JSON null")
	}
	return waitForRun(t, ch, callbackRoute(route), "FINISHED")
}

func callbackRoute(route string) string {
	if strings.HasPrefix(route, "faqs/") {
		return "webhooks/ingestion/faqs"
	}
	if route == "lectures/delete" {
		return "webhooks/ingestion"
	}
	return "pipelines/" + route
}

func TestParity(t *testing.T) {
	if os.Getenv("PYRIS_PARITY") != "true" {
		t.Skip("run with integration/compose.yml")
	}
	f := startFixture(t)
	old, newer := health(t, reference, false), health(t, candidate, false)
	if old["bootId"] == newer["bootId"] || newer["bootId"] != health(t, candidate, false)["bootId"] {
		t.Fatal("boot id must be unique and stable")
	}
	delete(old, "bootId")
	delete(newer, "bootId")
	compare(t, old, newer)

	for _, feature := range []string{"CHAT", "COMPETENCY_GENERATION", "INCONSISTENCY_CHECK", "TUTOR_SUGGESTION", "REWRITING", "LECTURE_INGESTION", "FAQ_INGESTION", "AUTONOMOUS_TUTOR", "STRUGGLE_INTERVENTION"} {
		t.Run("variants/"+feature, func(t *testing.T) {
			path := "/pipelines/" + feature + "/variants"
			ref := request(t, reference, path, "limited", nil, 200)
			if len(ref.([]any)) == 0 {
				t.Fatal("empty reference variants")
			}
			compare(t, ref, request(t, candidate, path, "limited", nil, 200))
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
		{"missing-unit-metadata", "/webhooks/lectures/metadata", "limited", object{"courseId": 1, "lectureId": 2, "lectureUnitId": 3, "baseUrl": base}, 404},
		{"missing-unit-visibility", "/webhooks/lectures/visibility", "limited", object{"courseId": 1, "lectureId": 2, "lectureUnitId": 3, "baseUrl": base}, 404},
		{"empty-search", "/search/lectures", "limited", object{"query": "recursion", "artemisBaseUrl": base, "accessContext": object{"courseIds": []int{}}}, 200},
		{"search-with-model-selection", "/search/lectures", "limited", object{"query": "recursion", "artemisBaseUrl": base, "selection": "LOCAL_AI", "accessContext": object{"courseIds": []int{}}}, 200},
		{"unknown-variant", "/pipelines/chat/run", "limited", object{"settings": object{"authenticationToken": "only-for-validation", "artemisBaseUrl": base, "variant": "bad"}, "chatMode": "COURSE_CHAT", "user": object{"id": 10}, "course": object{"id": 1}}, 400},
		{"legacy-alias", "/search/lectures", "limited", object{"query": "recursion", "artemis_base_url": base, "limit": "3", "unknown": true, "course_ids": []int{}}, 200},
		{"missing-base", "/faq-census", "limited", nil, 422},
		{"bad-id", "/courses/x/ingestion-census?base_url=http%3A%2F%2Fparity%3A19091", "limited", nil, 422},
		{"blank-query", "/search/lectures", "limited", object{"artemisBaseUrl": base, "query": "   "}, 422},
		{"null-limit", "/search/lectures", "limited", object{"artemisBaseUrl": base, "query": "recursion", "limit": nil}, 422},
		{"legacy-name-disabled", "/pipelines/chat/run", "limited", object{"settings": object{"artemis_base_url": base, "authenticationToken": "only-for-validation"}, "user": object{"id": 7}, "course": object{"id": 1}, "chatMode": "COURSE_CHAT"}, 422},
		{"invalid-query", "/search/lectures", "limited", object{"artemisBaseUrl": base, "limit": 21, "query": "recursion"}, 422},
		{"secret-redaction", "/pipelines/chat/run", "limited", object{"settings": object{"authenticationToken": "only-for-validation", "artemisBaseUrl": base}}, 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := request(t, reference, tc.route, tc.key, tc.body, tc.status)
			b := request(t, candidate, tc.route, tc.key, tc.body, tc.status)
			if tc.status == 422 {
				var locations [][]string
				for _, v := range []any{a, b} {
					m := v.(object)
					if data, exists := m["data"]; !exists || m["status_code"] != float64(10422) || data != nil || !strings.Contains(m["message"].(string), ".") ||
						strings.Contains(fmt.Sprint(v), "only-for-validation") {
						t.Fatalf("wrong validation envelope %v", m)
					}
					var paths []string
					for _, problem := range strings.Split(m["message"].(string), "; ") {
						field, _, _ := strings.Cut(problem, ":")
						paths = append(paths, field)
					}
					slices.Sort(paths)
					locations = append(locations, slices.Compact(paths))
				}
				compare(t, locations[0], locations[1])
				return
			}
			compare(t, a, b)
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
			compare(t, results[0], results[1])
		}
	})
	t.Run("api-surface", func(t *testing.T) {
		spec := func(server string) object {
			return request(t, strings.TrimSuffix(server, "/api/v1"), "/openapi.json", "", nil, 200).(object)["paths"].(object)
		}
		before, after := spec(reference), spec(candidate)
		for path, def := range before {
			for method := range def.(object) {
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
					id := name + fmt.Sprint(len(results))
					body := pipeline(name, id)
					f.takeRequests()
					frames := submit(t, f, server, name, id, body)
					requests = append(requests, f.takeRequests())
					results = append(results, transcript(t, frames, name))
				}
				compare(t, results[0], results[1])
				if name != "global-search" { // It finds nothing and asks no model.
					compareRequests(t, requests[0], requests[1])
				}
			})
		}
	})
	t.Run("follow-ups", func(t *testing.T) { followUps(t, f) })
	t.Run("legacy-callback-without-run-id", func(t *testing.T) {
		var results []object
		for i, server := range []string{reference, candidate} {
			id := fmt.Sprintf("legacy-%d", i)
			dto := pipeline("chat", id)
			cfg := dto["settings"].(object)
			delete(cfg, "runId")
			cfg["authenticationToken"] = id
			frames := submit(t, f, server, "chat", id, dto)
			results = append(results, transcript(t, frames, "chat"))
		}
		compare(t, results[0], results[1])
	})
	t.Run("tutor-without-chat-mode", func(t *testing.T) {
		id := "tutor-without-mode"
		dto := pipeline("tutor-suggestion", id)
		delete(dto, "chatMode")
		request(t, reference, "/pipelines/tutor-suggestion/run", "limited", dto, 422)
		frames := submit(t, f, candidate, "tutor-suggestion", id, dto)
		if frames[len(frames)-1]["artifact"] != "Ask for a base case." {
			t.Fatal("missing tutor suggestion")
		}
	})
	t.Run("faq-upgrade-rollback", func(t *testing.T) { faqRoundtrip(t, f) })
	t.Run("lecture-upgrade-rollback", func(t *testing.T) { lectureRoundtrip(t, f) })
}

func pipeline(name, id string) object {
	cfg := settings(id)
	body := object{"settings": cfg}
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
			cfg["streamResponse"] = true
		}
	case "competency-extraction", "rewriting", "inconsistency-check":
		body = object{"execution": object{"settings": cfg}}
		switch name {
		case "competency-extraction":
			body["courseDescription"] = "Recursive functions and their base cases."
			body["taxonomyOptions"] = []string{"UNDERSTAND"}
		case "rewriting":
			cfg["variant"] = "problem_statement"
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

// Compare persisted results and billed usage. The number of ephemeral
// activity snapshots and the timing of partial updates can differ.
func transcript(t *testing.T, frames []object, name string) object {
	t.Helper()
	result := object{}
	var billing []string
	var seq float64
	for _, frame := range frames {
		if n, ok := frame["partialSeq"].(float64); ok {
			if n <= seq {
				t.Fatal("non-monotone stream sequence")
			}
			seq = n
		}
		for _, key := range []string{"result", "final", "sessionTitle", "suggestions", "action", "confidence", "rationale", "artifact", "answer", "sources", "entitySources", "citationSourceTypes"} {
			value := frame[key]
			if value != nil && !reflect.DeepEqual(value, []any{}) && value != "" {
				result[key] = value
			}
		}
		if tokens, ok := frame["tokens"].([]any); ok {
			for _, token := range tokens {
				b, _ := json.Marshal(token)
				billing = append(billing, string(b))
			}
		}
	}
	if name == "chat" && (seq == 0 || result["final"] != true || result["result"] != "Recursion needs a base case." || result["sessionTitle"] != "Recursion basics") {
		t.Fatalf("invalid chat transcript %+v, last partial %.0f", result, seq)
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

func faqRoundtrip(t *testing.T, f *fixture) {
	path := "/faq-census?base_url=" + url.QueryEscape(base)
	state := "/courses/42/faqs/17/ingestion-state?base_url=" + url.QueryEscape(base)
	faq := object{"faqId": 17, "courseId": 42, "questionTitle": "What is recursion?", "questionAnswer": "A self-call.", "contentFingerprint": "v1:old"}
	request(t, reference, state, "limited", nil, 404)
	for i, server := range []string{reference, candidate} {
		id := fmt.Sprintf("faq-%d", i)
		if i == 1 {
			faq["contentFingerprint"] = "v1:new"
		}
		submit(t, f, server, "faqs/ingest", id, object{"settings": settings(id), "pyrisFaqWebhookDTO": faq})
		a := request(t, reference, path, "limited", nil, 200)
		b := request(t, candidate, path, "limited", nil, 200)
		compare(t, a, b)
		entries := a.(object)["faqs"].([]any)
		if len(entries) != 1 || entries[0].(object)["ownedRowCount"] != float64(1) || entries[0].(object)["ownedFingerprint"] != faq["contentFingerprint"] {
			t.Fatalf("invalid FAQ census %v", a)
		}
		legacyState := strings.Replace(state, url.QueryEscape(base), url.QueryEscape(url.QueryEscape(base)), 1)
		if request(t, candidate, legacyState, "limited", nil, 200).(object)["state"] != "DONE" {
			t.Fatal("previous Artemis encoding lost the FAQ owner")
		}
		if request(t, candidate, state, "limited", nil, 200).(object)["state"] != "DONE" {
			t.Fatal("missing FAQ state")
		}
	}
	// A provider rejection must not delete the previous good FAQ.
	badID := "faq-reject"
	ch := f.register(badID)
	faq["questionTitle"] = "EMBEDDING_REJECTED"
	request(t, candidate, "/webhooks/faqs/ingest", "limited", object{"settings": settings(badID), "pyrisFaqWebhookDTO": faq}, 202)
	waitForRun(t, ch, "webhooks/ingestion/faqs", "FAILED")
	if request(t, candidate, state, "limited", nil, 200).(object)["state"] != "DONE" {
		t.Fatal("failed embedding discarded the previous FAQ")
	}
	if request(t, candidate, strings.Replace(state, url.QueryEscape(base), url.QueryEscape("http://other.test"), 1), "fixture", nil, 200).(object)["state"] != "NOT_STARTED" {
		t.Fatal("FAQ leaked across installations")
	}
	submit(t, f, candidate, "faqs/delete", "faq-delete", object{"settings": settings("faq-delete"), "pyrisFaqWebhookDTO": object{"courseId": 42, "faqId": 17}})
	if len(request(t, reference, path, "limited", nil, 200).(object)["faqs"].([]any)) != 0 {
		t.Fatal("FAQ survived deletion")
	}
}
