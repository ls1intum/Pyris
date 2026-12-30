package vector

// This file tests the client with a real database. It only runs in Docker, see
// integration/compose.yml.

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestDockerWeaviate protects the upgrade of an old database and all operations
// on a real one. It starts with a collection as an early version created it,
// and checks that its rows survive, that installations with similar addresses
// are separated, and that writing, searching, scanning and deleting work with
// both kinds of vectors.
func TestDockerWeaviate(t *testing.T) {
	client := New(testDatabase(t), nil)
	t.Cleanup(func() { _ = client.Close() })
	for _, schema := range schemas {
		deleteSchema(t, client, schema.Class)
	}
	// Old version: unnamed vector, word-tokenized URL and several missing properties.
	legacy := map[string]any{
		"class": Lectures, "vectorizer": "none",
		"properties": []schemaProperty{courseID, lectureID, unitID, baseURL, searchableText("page_text_content", "")},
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

	if err := client.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !client.HasExactBaseURLs(Lectures) && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if !client.HasExactBaseURLs(Lectures) || !client.HasExactFAQBaseURLs() {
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
	grouped, err := client.DistinctInts(t.Context(), Lectures, "lecture_unit_id", query.Filter, 10)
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
	live, err := client.ConfirmStored(t.Context(), FAQs, faqs)
	if err != nil || len(live) != 1 || live[0].ID != faq1 {
		t.Fatalf("object-store-confirmed FAQs = %#v, %v", live, err)
	}
	deleteSchema(t, client, FAQs)
	if err := client.EnsureFAQCollection(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := client.Write(t.Context(), FAQs, objects[:1]); err != nil {
		t.Fatal(err)
	}

	pages := make([]Object, confirmBatchSize+111)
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
	// The deleted row stands between the two batches.
	wanted := make([]Hit, len(pages))
	for i, page := range pages {
		wanted[i].ID = page.ID
	}
	live, err = client.ConfirmStored(t.Context(), FAQs, slices.Insert(slices.Clone(wanted), confirmBatchSize, Hit{ID: faq2}))
	if err != nil || !reflect.DeepEqual(live, wanted) {
		t.Fatalf("confirmed %d of %d rows: %v", len(live), len(wanted), err)
	}

	deleteSchema(t, client, LectureUnits)
	reset, err := client.Search(t.Context(), LectureUnits, Query{Limit: 5, Properties: []string{"lecture_unit_id"}})
	if err != nil || len(reset) != 0 {
		t.Fatalf("search after replacing Weaviate schema: %v %v", reset, err)
	}
}

// deleteSchema removes a collection with all its rows.
func deleteSchema(t *testing.T, client *Client, collection string) {
	t.Helper()
	err := client.request(t.Context(), http.MethodDelete, "/v1/schema/"+collection, nil, nil)
	if err != nil && !hasStatus(err, http.StatusNotFound) {
		t.Fatal(err)
	}
}
