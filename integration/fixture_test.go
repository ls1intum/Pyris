package integration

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

// Both real containers call this deterministic provider and the same
// Artemis-compatible callback receiver, with synthetic records only.
const base = "http://parity:19091"

type object = map[string]any

type fixture struct {
	t          *testing.T
	mu         sync.Mutex
	frames     map[string]chan object
	claims     map[string][]object
	beats      map[string][]object
	modelCalls map[string]int
	requests   []string
}

func startFixture(t *testing.T) *fixture {
	f := &fixture{t: t, frames: map[string]chan object{}, claims: map[string][]object{}, beats: map[string][]object{}, modelCalls: map[string]int{}}
	listener, err := net.Listen("tcp", ":19091")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/", f.model)
	mux.HandleFunc("POST /api/iris/internal/ingestion/worker/{action}", f.worker)
	mux.HandleFunc("POST /api/iris/internal/", f.callback)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return f
}

func (f *fixture) register(id string) <-chan object {
	f.mu.Lock()
	defer f.mu.Unlock()
	frames := make(chan object, 256)
	f.frames[id] = frames
	return frames
}

func (f *fixture) callback(w http.ResponseWriter, r *http.Request) {
	_, suffix, ok := strings.Cut(r.URL.Path, "/runs/")
	id, action, _ := strings.Cut(suffix, "/")
	credential := id + "-token"
	if strings.HasPrefix(id, "legacy-") {
		credential = id
	}
	if !ok || (action != "status" && action != "command") || r.Header.Get("Authorization") != "Bearer "+credential {
		f.t.Errorf("invalid callback path or run credential at %s", r.URL.Path)
		w.WriteHeader(403)
		return
	}
	var body object
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		f.t.Error(err)
		w.WriteHeader(400)
		return
	}
	f.mu.Lock()
	stream := f.frames[id]
	f.mu.Unlock()
	if stream == nil {
		f.t.Errorf("unknown run %s", id)
		w.WriteHeader(404)
		return
	}
	body["_path"] = r.URL.Path
	stream <- body
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"applied":true}`)
}

func (f *fixture) worker(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "limited" {
		f.t.Error("worker lost the announcing key")
		w.WriteHeader(403)
		return
	}
	var body object
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		w.WriteHeader(400)
		return
	}
	boot, _ := body["bootId"].(string)
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.PathValue("action") {
	case "claim":
		jobs := f.claims[boot]
		if jobs == nil {
			jobs = []object{}
		}
		delete(f.claims, boot)
		if maxJobs, ok := body["maxJobs"].(float64); !ok || maxJobs < 1 || maxJobs > 2 {
			f.t.Error("invalid claim capacity")
		}
		_ = json.NewEncoder(w).Encode(object{"jobs": jobs})
	case "heartbeat":
		f.beats[boot] = append(f.beats[boot], body)
		_ = json.NewEncoder(w).Encode(object{"revokedRunIds": []string{}})
	default:
		w.WriteHeader(404)
	}
}

func (f *fixture) model(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer fixture" {
		f.t.Error("provider authorization mismatch")
		w.WriteHeader(403)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var req struct {
		Model     string
		Input     []json.RawMessage
		Documents []string
		Stream    bool
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		f.t.Errorf("bad provider request: %v", err)
		w.WriteHeader(400)
		return
	}
	if bytes.Contains(raw, []byte("-token\"")) {
		f.t.Error("run credential reached the provider")
	}
	f.mu.Lock()
	f.modelCalls[req.Model]++
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	switch r.URL.Path {
	case "/v1/embeddings":
		if bytes.Contains(raw, []byte("EMBEDDING_REJECTED")) {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid"}}`)
			return
		}
		data := make([]object, len(req.Input))
		for i := range data {
			data[i] = object{"object": "embedding", "index": i, "embedding": []float64{0.25, 0.5, 0.75, 1}}
		}
		_ = enc.Encode(object{"data": data, "object": "list", "model": req.Model, "usage": object{"prompt_tokens": 4, "total_tokens": 4}})
		return
	case "/v1/rerank":
		data := make([]object, len(req.Documents))
		for i := range data {
			data[i] = object{"index": i, "relevance_score": 0.95 - float64(i)*0.001}
		}
		_ = enc.Encode(object{"results": data})
		return
	case "/v1/chat/completions", "/v1/responses":
		if problem := f.record(r.URL.Path, raw); problem != "" {
			f.t.Errorf("%s: %s", req.Model, problem)
			w.WriteHeader(400)
			_ = enc.Encode(object{"error": object{"message": problem, "type": "invalid_request_error", "code": "invalid_value"}})
			return
		}
	default:
		f.t.Errorf("unexpected provider path %s", r.URL.Path)
		w.WriteHeader(404)
		return
	}

	text := "Recursion needs a base case."
	switch req.Model {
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
		if bytes.Contains(raw, []byte(`"image_url"`)) {
			text = `{"display_page_number":1,"academic_description":"Every recursive function needs a base case."}`
			time.Sleep(650 * time.Millisecond)
		}
	}
	if r.URL.Path == "/v1/responses" {
		f.response(w, req.Model, text, req.Stream)
		return
	}
	counters := object{"prompt_tokens": 13, "completion_tokens": 6, "total_tokens": 19, "prompt_tokens_details": object{"cached_tokens": 3}}
	message := object{"role": "assistant", "content": text}
	if !req.Stream {
		_ = enc.Encode(object{"model": req.Model, "id": "response-id", "object": "chat.completion", "created": 1,
			"choices": []object{{"index": 0, "message": message, "finish_reason": "stop"}}, "usage": counters})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for i, chunk := range []string{text[:10], text[10:]} {
		event := object{"model": req.Model, "id": "response-id", "object": "chat.completion.chunk", "created": 1,
			"choices": []object{{"index": 0, "delta": object{"role": "assistant", "content": chunk}}}}
		if i == 1 {
			event["usage"] = counters
			event["choices"].([]object)[0]["finish_reason"] = "stop"
		}
		b, _ := json.Marshal(event)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		w.(http.Flusher).Flush()
		if i == 0 {
			time.Sleep(550 * time.Millisecond)
		}
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// A one-page PDF with selectable text and one visible slide number. Use
// the real PDF tools in each image without keeping a binary test file.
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
