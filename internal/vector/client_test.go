package vector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ls1intum/Pyris/internal/config"
)

func TestGraphQL(t *testing.T) {
	httpTest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/graphql" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Errorf("unexpected GraphQL request: %s %s", r.Method, r.URL.Path)
		}
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req["query"] == "broken" {
			io.WriteString(w, `{"data":{"partial":true},"errors":[{"message":"invalid predicate"}]}`)
			return
		}
		io.WriteString(w, `{"data":{"value":15}}`)
	}))
	defer httpTest.Close()
	client := &Client{endpoint: httpTest.URL, apiKey: "local-test", http: httpTest.Client()}
	var result struct{ Value int }
	if err := client.GraphQL(t.Context(), "some query", &result); err != nil || result.Value != 15 {
		t.Fatalf("GraphQL result = %#v, %v", result, err)
	}
	if err := client.GraphQL(t.Context(), "broken", &result); err == nil {
		t.Fatal("GraphQL accepted a partial response with errors")
	}
}

func TestBatchRetriesOnlyFailedObjects(t *testing.T) {
	var mu sync.Mutex
	var got [][]string
	httpTest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Objects []Object }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		ids := make([]string, len(req.Objects))
		for i, object := range req.Objects {
			ids[i] = object.ID
		}
		mu.Lock()
		defer mu.Unlock()
		got = append(got, ids)
		if len(got) == 1 {
			io.WriteString(w, `[{"id":"second","result":{"status":"FAILED","errors":{"error":[{"message":"read only"}]}}},{"id":"first","result":{"status":"SUCCESS"}}]`)
			return
		}
		io.WriteString(w, `[{"id":"second","result":{"status":"SUCCESS"}}]`)
	}))
	defer httpTest.Close()
	client := &Client{endpoint: httpTest.URL, http: httpTest.Client()}
	err := client.Write(t.Context(), FAQs, []Object{{ID: "first"}, {ID: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || len(got[0]) != 2 || len(got[1]) != 1 || got[1][0] != "second" {
		t.Fatalf("expected the retry to keep the second ID and omit the first, got %v", got)
	}
}

func TestRetryCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	err := retry(ctx, func() error {
		cancel()
		return &statusError{code: http.StatusTooManyRequests, message: "rate limited"}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Weaviate can accept a connection and never answer. Six attempts of 30
// seconds each would keep a student waiting for three minutes.
func TestSilentDatabaseIsNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempts := 0
		client := New(config.Weaviate{Host: "weaviate.test", Port: 80}, &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			attempts++
			<-r.Context().Done()
			return nil, r.Context().Err()
		})})
		defer client.Close()
		start := time.Now()
		var out any
		err := client.GraphQL(t.Context(), "{}", &out)
		if !errors.Is(err, context.DeadlineExceeded) || attempts != 1 || time.Since(start) != requestTimeout {
			t.Errorf("%d attempts in %v: %v", attempts, time.Since(start), err)
		}
	})
	if transient(status.Error(codes.DeadlineExceeded, "context deadline exceeded")) || !transient(status.Error(codes.Unavailable, "connection refused")) {
		t.Error("wrong classification of gRPC failures")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransientBudgetExhaustion(t *testing.T) {
	ctx := context.WithValue(t.Context(), retryContextKey{}, &retryBudget{})
	for _, tt := range []struct {
		code        int
		rateLimited bool
	}{
		{http.StatusTooManyRequests, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusUnprocessableEntity, false},
	} {
		calls := 0
		err := retry(ctx, func() error {
			calls++
			return &statusError{code: tt.code}
		})
		if calls != 1 || errors.Is(err, ErrRateLimited) != tt.rateLimited {
			t.Errorf("HTTP %d: attempts=%d error=%v", tt.code, calls, err)
		}
	}
}

func dialect(t *testing.T) config.Weaviate {
	t.Helper()
	port := os.Getenv("PYRIS_TEST_VECTOR_WEAVIATE_PORT")
	if port == "" {
		t.Skip("requires a disposable local 1.37.9 Weaviate")
	}
	httpPort, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	grpcPort, err := strconv.Atoi(os.Getenv("PYRIS_TEST_VECTOR_WEAVIATE_GRPC_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	return config.Weaviate{Host: "127.0.0.1", Port: httpPort, GRPCPort: grpcPort}
}

func TestDockerWeaviate(t *testing.T) {
	client := New(dialect(t), nil)
	t.Cleanup(func() { _ = client.Close() })
	for _, schema := range schemas {
		deleteSchema(t, client, schema.Class)
	}
	// Old version: unnamed vector, word-tokenized URL and several missing properties.
	legacy := map[string]any{
		"class": Lectures, "vectorizer": "none",
		"properties": []schemaProperty{courseID, lectureID, unitID, baseURL, searchable("page_text_content", "")},
	}
	if err := client.request(t.Context(), http.MethodPost, "/v1/schema", legacy, nil); err != nil {
		t.Fatal(err)
	}
	const (
		ownedURL = "https://artemis.example"
		otherURL = "https://artemis-test.artemis.example"
		course   = 2147483648
		unit     = 2147483652
	)
	oldID := uuid.NewString()
	foreignID := uuid.NewString()
	for _, row := range []Object{
		{ID: oldID, Vector: []float32{1, 0, 0}, Properties: map[string]any{"course_id": course, "lecture_id": 7, "lecture_unit_id": unit, "base_url": ownedURL, "page_text_content": "search text"}},
		{ID: foreignID, Vector: []float32{0, 1, 0}, Properties: map[string]any{"course_id": course, "lecture_id": 7, "lecture_unit_id": unit, "base_url": otherURL, "page_text_content": "foreign text"}},
	} {
		if err := client.Write(t.Context(), Lectures, []Object{row}); err != nil {
			t.Fatal(err)
		}
	}

	if err := client.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !client.InstanceExact(Lectures) && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if !client.InstanceExact(Lectures) || !client.FAQBaseURLExact() {
		t.Fatal("field-tokenized URL indexes were not enabled")
	}
	row, err := client.Get(t.Context(), Lectures, oldID)
	if err != nil || row.Properties["base_url_exact"] != ownedURL || len(row.Vector) != 3 || row.Vector[0] != 1 {
		t.Fatalf("migrated legacy row = %#v, %v", row, err)
	}
	query := Query{
		Filter:     And(client.InstanceFilter(Lectures, ownedURL), ContainsAny("course_id", []int{course})),
		Properties: []string{"course_id", "lecture_unit_id", "base_url"},
		Limit:      10,
		Hybrid:     &Hybrid{Query: "search text", Vector: []float32{1, 0, 0}, Alpha: 0.5},
	}
	found, err := client.Search(t.Context(), Lectures, query)
	if err != nil || len(found) != 1 || found[0].ID != oldID || found[0].Properties["course_id"] != course {
		t.Fatalf("legacy hybrid query = %#v, %v", found, err)
	}
	grouped, err := client.GroupInts(t.Context(), Lectures, "lecture_unit_id", query.Filter, 10)
	if err != nil || len(grouped) != 1 || grouped[0] != unit {
		t.Fatalf("integer aggregation = %#v, %v", grouped, err)
	}

	faq1, faq2 := uuid.NewString(), uuid.NewString()
	objects := []Object{
		{ID: faq1, Vector: []float32{1, 0, 0}, Properties: map[string]any{"base_url": ownedURL, "course_id": course, "faq_id": 10, "question_title": "Data structures"}},
		{ID: faq2, Vector: []float32{0, 1, 0}, Properties: map[string]any{"base_url": ownedURL, "course_id": course, "faq_id": 11, "question_title": "Operating systems"}},
	}
	if err := client.Write(t.Context(), FAQs, objects); err != nil {
		t.Fatal(err)
	}
	faqQuery := Query{
		Filter: And(client.InstanceFilter(FAQs, ownedURL), Equal("course_id", course)),
		Limit:  10, Hybrid: &Hybrid{Query: "Data structures", Vector: []float32{1, 0, 0}, Alpha: 0.5},
		Properties: []string{"question_title"},
	}
	faqs, err := client.Search(t.Context(), FAQs, faqQuery)
	if err != nil || len(faqs) != 2 || faqs[0].ID != faq1 || faqs[0].Score <= faqs[1].Score {
		t.Fatalf("named vector hybrid query = %#v, %v", faqs, err)
	}
	objects[0].Properties["question_title"] = "Algorithms"
	if err := client.Write(t.Context(), FAQs, objects[:1]); err != nil {
		t.Fatal(err)
	}
	replaced, err := client.Get(t.Context(), FAQs, faq1)
	if err != nil || replaced.Properties["question_title"] != "Algorithms" || len(replaced.Vectors["default"]) != 3 {
		t.Fatalf("named vector upsert = %#v, %v", replaced, err)
	}
	deleted, err := client.Delete(t.Context(), FAQs, And(faqQuery.Filter, IDNotIn([]string{faq1})))
	if err != nil || deleted != 1 {
		t.Fatalf("scoped batch delete = %d, %v", deleted, err)
	}
	live, err := client.Confirm(t.Context(), FAQs, faqs, 2)
	if err != nil || len(live) != 1 || live[0].ID != faq1 {
		t.Fatalf("object-store-confirmed FAQs = %#v, %v", live, err)
	}
	deleteSchema(t, client, FAQs)
	if err := client.EnsureFAQs(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := client.Write(t.Context(), FAQs, objects[:1]); err != nil {
		t.Fatal(err)
	}

	pages := make([]Object, 211)
	for i := range pages {
		pages[i] = Object{ID: uuid.NewString(), Vector: []float32{1, 0, 0},
			Properties: map[string]any{"base_url": ownedURL, "course_id": course, "faq_id": i + 100}}
	}
	if err := client.Write(t.Context(), FAQs, pages); err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool)
	err = client.Scan(t.Context(), FAQs, []string{"course_id"}, func(row Hit) error {
		if known[row.ID] || row.Properties["course_id"] != course {
			return errors.New("duplicate or misprojected row in cursor scan")
		}
		known[row.ID] = true
		return nil
	})
	if err != nil || len(known) != len(pages)+1 {
		t.Fatalf("cursor scan saw %d rows: %v", len(known), err)
	}

	deleteSchema(t, client, LectureUnits)
	reset, err := client.Search(t.Context(), LectureUnits, Query{Limit: 5, Properties: []string{"lecture_unit_id"}})
	if err != nil || len(reset) != 0 {
		t.Fatalf("search after replacing Weaviate schema: %v %v", reset, err)
	}
}

func deleteSchema(t *testing.T, client *Client, collection string) {
	t.Helper()
	err := client.request(t.Context(), http.MethodDelete, "/v1/schema/"+collection, nil, nil)
	if err != nil && !statusIs(err, http.StatusNotFound) {
		t.Fatal(err)
	}
}
