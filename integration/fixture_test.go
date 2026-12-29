package integration

// This file contains the replacement for Artemis and the model provider.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// artemisURL is the address under which both services reach [fakeArtemis].
const artemisURL = "http://parity:19091"

// object is any JSON object.
type object = map[string]any

// fakeArtemis answers both services in the same way and records what they send.
// All content is artificial.
type fakeArtemis struct {
	// t is the test of the whole run. Handlers report wrong requests to it.
	t *testing.T
	// mu protects all fields below. The two services and the test use them at
	// the same time.
	mu sync.Mutex
	// frames contains a channel with the callbacks for each expected run ID.
	frames map[string]chan object
	// claims contains the lecture jobs that wait for a worker, by its boot ID.
	claims map[string][]object
	// heartbeats contains the received heartbeats by boot ID.
	heartbeats map[string][]object
	// modelCalls counts the requests for each model.
	modelCalls map[string]int
	// modelRequests contains the requests to chat models since the last call of
	// [fakeArtemis.takeModelRequests].
	modelRequests []string
}

// startFakeArtemis starts the server and stops it at the end of the test.
func startFakeArtemis(t *testing.T) *fakeArtemis {
	created := &fakeArtemis{t: t, frames: map[string]chan object{}, claims: map[string][]object{}, heartbeats: map[string][]object{}, modelCalls: map[string]int{}}
	listener, err := net.Listen("tcp", ":19091")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/", created.serveModel)
	mux.HandleFunc("POST /api/iris/internal/ingestion/worker/{action}", created.serveWorker)
	mux.HandleFunc("POST /api/iris/internal/", created.serveCallback)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return created
}

// expectRun returns the channel for the callbacks of a run. Call it before the
// run starts, because an unknown run is an error.
func (a *fakeArtemis) expectRun(runID string) <-chan object {
	a.mu.Lock()
	defer a.mu.Unlock()
	frames := make(chan object, 256)
	a.frames[runID] = frames
	return frames
}

// serveCallback receives a callback and checks its address and its credential.
// Run IDs that begin with "legacy-" stand for an older Artemis, where the ID
// and the credential are the same.
func (a *fakeArtemis) serveCallback(w http.ResponseWriter, r *http.Request) {
	_, suffix, ok := strings.Cut(r.URL.Path, "/runs/")
	runID, action, _ := strings.Cut(suffix, "/")
	credential := runID + "-token"
	if strings.HasPrefix(runID, "legacy-") {
		credential = runID
	}
	if !ok || (action != "status" && action != "command") || r.Header.Get("Authorization") != "Bearer "+credential {
		a.t.Errorf("invalid callback path or run credential at %s", r.URL.Path)
		w.WriteHeader(403)
		return
	}
	var body object
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		a.t.Error(err)
		w.WriteHeader(400)
		return
	}
	a.mu.Lock()
	stream := a.frames[runID]
	a.mu.Unlock()
	if stream == nil {
		a.t.Errorf("unknown run %s", runID)
		w.WriteHeader(404)
		return
	}
	body["_path"] = r.URL.Path
	stream <- body
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"applied":true}`)
}

// serveWorker plays the queue of lecture jobs.
func (a *fakeArtemis) serveWorker(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "limited" {
		a.t.Error("worker lost the announcing key")
		w.WriteHeader(403)
		return
	}
	var body object
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		w.WriteHeader(400)
		return
	}
	bootID, _ := body["bootId"].(string)
	a.mu.Lock()
	defer a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.PathValue("action") {
	case "claim":
		jobs := a.claims[bootID]
		if jobs == nil {
			jobs = []object{}
		}
		delete(a.claims, bootID)
		if maxJobs, ok := body["maxJobs"].(float64); !ok || maxJobs < 1 || maxJobs > 2 {
			a.t.Error("invalid claim capacity")
		}
		_ = json.NewEncoder(w).Encode(object{"jobs": jobs})
	case "heartbeat":
		a.heartbeats[bootID] = append(a.heartbeats[bootID], body)
		_ = json.NewEncoder(w).Encode(object{"revokedRunIds": []string{}})
	default:
		w.WriteHeader(404)
	}
}

// serveModel plays all model providers. The answer depends only on the name of
// the model and the content of the request. It also fails the test if the
// credential of a run appears in a request.
func (a *fakeArtemis) serveModel(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer fixture" {
		a.t.Error("provider authorization mismatch")
		w.WriteHeader(403)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var request struct {
		Model     string
		Input     []json.RawMessage
		Documents []string
		Stream    bool
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		a.t.Errorf("bad provider request: %v", err)
		w.WriteHeader(400)
		return
	}
	if bytes.Contains(raw, []byte("-token\"")) {
		a.t.Error("run credential reached the provider")
	}
	a.mu.Lock()
	a.modelCalls[request.Model]++
	a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	encoder := json.NewEncoder(w)
	switch r.URL.Path {
	case "/v1/embeddings":
		if bytes.Contains(raw, []byte("EMBEDDING_REJECTED")) {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid"}}`)
			return
		}
		data := make([]object, len(request.Input))
		for i := range data {
			data[i] = object{"object": "embedding", "index": i, "embedding": []float64{0.25, 0.5, 0.75, 1}}
		}
		_ = encoder.Encode(object{"data": data, "object": "list", "model": request.Model, "usage": object{"prompt_tokens": 4, "total_tokens": 4}})
		return
	case "/v1/rerank":
		data := make([]object, len(request.Documents))
		for i := range data {
			data[i] = object{"index": i, "relevance_score": 0.95 - float64(i)*0.001}
		}
		_ = encoder.Encode(object{"results": data})
		return
	case "/v1/chat/completions", "/v1/responses":
		if problem := a.recordModelRequest(r.URL.Path, raw); problem != "" {
			a.t.Errorf("%s: %s", request.Model, problem)
			w.WriteHeader(400)
			_ = encoder.Encode(object{"error": object{"message": problem, "type": "invalid_request_error", "code": "invalid_value"}})
			return
		}
	default:
		a.t.Errorf("unexpected provider path %s", r.URL.Path)
		w.WriteHeader(404)
		return
	}

	text := "Recursion needs a base case."
	switch request.Model {
	case "competencies":
		text = `{"title":"Recursive functions","description":"Explain a base case.","taxonomy":"UNDERSTAND"}`
	case "title":
		text = `{"decision":"update","title":"Recursion basics"}`
	case "questions":
		text = `{"questions":["Which case stops recursion?","Can we trace one call?"]}`
	case "rewrite":
		text = "```markdown\nExplain the base case.\n```"
	case "check":
		text = "# Summary of Consistency Issues\nThe base case is missing."
	case "tutor", "tutor-responses":
		text = `{"reply":"Try the smallest input.","suggestions":"Ask for a base case."}`
	case "autonomous":
		text = "Answer: Trace the first two calls.\nProbability: 0.9"
	case "struggle":
		text = `{"action":"silent","message":null,"confidence":0.8,"rationale":"More context is needed."}`
	case "search":
		text = "The base case stops recursion.[1]"
	case "slides":
		// The pause makes the ingestion long enough for a heartbeat.
		if bytes.Contains(raw, []byte(`"image_url"`)) {
			text = `{"display_page_number":1,"academic_description":"Every recursive function needs a base case."}`
			time.Sleep(650 * time.Millisecond)
		}
	}
	if r.URL.Path == "/v1/responses" {
		a.writeResponsesReply(w, request.Model, text, request.Stream)
		return
	}
	counters := object{"prompt_tokens": 13, "completion_tokens": 6, "total_tokens": 19, "prompt_tokens_details": object{"cached_tokens": 3}}
	message := object{"role": "assistant", "content": text}
	if !request.Stream {
		_ = encoder.Encode(object{"model": request.Model, "id": "response-id", "object": "chat.completion", "created": 1,
			"choices": []object{{"index": 0, "message": message, "finish_reason": "stop"}}, "usage": counters})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	// The pause between the two parts is longer than the interval between
	// drafts, so at least one draft must be sent.
	for i, chunk := range []string{text[:10], text[10:]} {
		event := object{"model": request.Model, "id": "response-id", "object": "chat.completion.chunk", "created": 1,
			"choices": []object{{"index": 0, "delta": object{"role": "assistant", "content": chunk}}}}
		if i == 1 {
			event["usage"] = counters
			event["choices"].([]object)[0]["finish_reason"] = "stop"
		}
		encoded, _ := json.Marshal(event)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", encoded)
		w.(http.Flusher).Flush()
		if i == 0 {
			time.Sleep(550 * time.Millisecond)
		}
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// lecturePDF returns a PDF with one page in base64. The page has text and a
// printed number. Building it here tests the PDF tools of both images without a
// binary file in the repository.
func lecturePDF() string {
	content := "BT /F1 14 Tf 50 130 Td (Recursion needs a base case.) Tj 210 -100 Td (1) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 320 180] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}
	var pdf, offsets strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	for i, data := range objects {
		fmt.Fprintf(&offsets, "%010d 00000 n \n", pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, data)
	}
	start := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 6\n0000000000 65535 f \n%strailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", offsets.String(), start)
	return base64.StdEncoding.EncodeToString([]byte(pdf.String()))
}
