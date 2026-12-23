package vector

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ls1intum/Pyris/internal/guard"
)

const (
	Lectures              = "Lectures"
	LectureTranscriptions = "LectureTranscriptions"
	LectureUnitSegments   = "LectureUnitSegments"
	LectureUnits          = "LectureUnits"
	FAQs                  = "Faqs"
	exactMarker           = "iris:base_url_exact=v1"
)

type schemaProperty struct {
	Name            string   `json:"name"`
	DataType        []string `json:"dataType"`
	Description     string   `json:"description,omitempty"`
	Tokenization    string   `json:"tokenization,omitempty"`
	IndexSearchable bool     `json:"indexSearchable"`
}

type collectionSchema struct {
	Class        string                     `json:"class"`
	Description  string                     `json:"description,omitempty"`
	Properties   []schemaProperty           `json:"properties"`
	VectorConfig map[string]json.RawMessage `json:"vectorConfig,omitempty"`
}

func property(name, dataType, description string) schemaProperty {
	return schemaProperty{Name: name, DataType: []string{dataType}, Description: description}
}

func searchable(name, description string) schemaProperty {
	p := property(name, "text", description)
	p.IndexSearchable = true
	return p
}

var (
	courseID      = property("course_id", "int", "The ID of the course")
	lectureID     = property("lecture_id", "int", "The ID of the lecture")
	unitID        = property("lecture_unit_id", "int", "The ID of the lecture unit")
	pageNumber    = property("page_number", "int", "The page number of the slide")
	displayNumber = property("display_page_number", "int", "Page number displayed on slide (extracted), -1 if not found")
	courseName    = property("course_name", "text", "The name of the course")
	courseLang    = property("course_language", "text", "The language of the course")
	baseURL       = property("base_url", "text", "The base URL of the website where the lecture unit is hosted")
	exactBaseURL  = schemaProperty{
		Name: "base_url_exact", DataType: []string{"text"}, Tokenization: "field",
		Description: "The base URL of the Artemis instance, matched exactly",
	}
	faqBaseURL = schemaProperty{
		Name: "base_url", DataType: []string{"text"}, Tokenization: "field",
		Description: "The base URL of the Artemis instance the FAQ belongs to",
	}
	runID = property("ingestion_run_id", "text", "Id of the ingestion run that wrote this row; rows of other runs are swept after a successful write")
)

var schemas = []collectionSchema{
	{
		Class: Lectures, Description: exactMarker,
		Properties: []schemaProperty{
			courseID, courseLang, lectureID, unitID,
			searchable("page_text_content", "The content of the lecture slide"),
			pageNumber, displayNumber, baseURL, exactBaseURL,
			property("attachment_version", "int", "The version of the page"),
			property("hidden_until", "date", "UTC timestamp until which this slide is hidden from student-level retrieval"),
			runID,
		},
	},
	{
		Class: LectureTranscriptions, Description: exactMarker,
		Properties: []schemaProperty{
			courseID, lectureID, property("language", "text", "The language of the text"),
			property("segment_start_time", "number", "The start time of the segment"),
			property("segment_end_time", "number", "The end time of the segment"),
			unitID, pageNumber,
			searchable("segment_text", "The transcription of the segment"),
			searchable("segment_summary", "The summary of the text of the segment"),
			baseURL, exactBaseURL,
			property("content_fingerprint", "text", "Fingerprint of the source content this row was derived from, stamped verbatim as sent by Artemis"),
			runID,
		},
	},
	{
		Class: LectureUnitSegments, Description: exactMarker,
		Properties: []schemaProperty{
			courseID, lectureID, unitID, pageNumber, displayNumber,
			searchable("segment_summary", "The summary of the transcription and the lecture content of the segment"),
			baseURL, exactBaseURL,
			property("hidden_until", "date", "UTC timestamp until which this slide-backed summary is hidden"),
			property("content_fingerprint", "text", "Fingerprint of the source content this summary was derived from, stamped verbatim as sent by Artemis"),
			property("transcriptions", LectureTranscriptions, ""), property("slides", Lectures, ""),
		},
	},
	{
		Class: LectureUnits, Description: exactMarker,
		Properties: []schemaProperty{
			courseID, courseName, property("course_description", "text", "The description of the course"), courseLang,
			lectureID, property("lecture_name", "text", "The name of the lecture"), unitID,
			property("lecture_unit_name", "text", "The name of the lecture unit"),
			property("lecture_unit_link", "text", "The link to the lecture unit"),
			property("video_link", "text", "The link to the video of the lecture unit"),
			baseURL, exactBaseURL,
			searchable("lecture_unit_summary", "The summary of the lecture unit"),
			property("release_date", "date", "UTC release timestamp for student-level retrieval; null means released"),
			property("slide_visibility", "text", "Latest serialized slide visibility snapshot from Artemis"),
			property("content_fingerprint", "text", "Fingerprint of the ingested source content, stamped verbatim as sent by Artemis"),
			runID,
			property("expected_chunk_counts", "text", "JSON map of page number to prepared chunk count, so completeness is verifiable below page granularity"),
			property("ingestion_pipeline_version", "int", "Ingestion pipeline version that produced this unit's content"),
			property("quality_score", "number", "Deterministic quality score of the ingested content (0..1)"),
			property("quality_flags", "text", "JSON list of deterministic quality findings for this unit"),
		},
	},
	{
		Class: FAQs,
		Properties: []schemaProperty{
			courseID, courseName, property("course_description", "text", "The description of the course"), courseLang,
			property("faq_id", "int", "The ID of the FAQ"),
			searchable("question_title", "The title of the FAQ"),
			searchable("question_answer", "The answer of the FAQ"),
			faqBaseURL,
			property("content_fingerprint", "text", "Fingerprint of the FAQ content, computed by Artemis and reported back by the FAQ census"),
		},
	},
}

var defaultVector = map[string]json.RawMessage{
	"default": json.RawMessage(`{"vectorizer":{"none":{}},"vectorIndexType":"hnsw","vectorIndexConfig":{"distance":"cosine"}}`),
}

type schemaSetup struct {
	done chan struct{}
	err  error
}

// Ensure creates missing collections and adds missing properties to earlier
// Pyris schemas. Existing indexes, descriptions and object vectors are preserved.
func (c *Client) Ensure(ctx context.Context) error {
	c.schemasMu.Lock()
	switch {
	case c.schemaReady:
		c.schemasMu.Unlock()
		return nil
	case c.schemaSetup != nil:
		current := c.schemaSetup
		c.schemasMu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-current.done:
			return current.err
		}
	}
	setup := &schemaSetup{done: make(chan struct{})}
	c.schemaSetup = setup
	c.schemasMu.Unlock()

	backfill, err := c.ensureSchemas(ctx)
	c.schemasMu.Lock()
	setup.err = err
	c.schemaReady = err == nil
	c.schemaSetup = nil
	close(setup.done)
	c.schemasMu.Unlock()
	if err == nil && len(backfill) > 0 {
		go guard.Do(c.ctx, func() { c.backfill(backfill) })
	}
	return err
}

func (c *Client) ensureSchemas(ctx context.Context) ([]string, error) {
	var current struct{ Classes []collectionSchema }
	if err := c.request(ctx, http.MethodGet, "/v1/schema", nil, &current); err != nil {
		return nil, err
	}
	byName := make(map[string]collectionSchema, len(current.Classes))
	for _, schema := range current.Classes {
		byName[schema.Class] = schema
	}

	var backfill []string
	for _, desired := range schemas {
		stored, existed := byName[desired.Class]
		if !existed {
			var err error
			stored, existed, err = c.createCollection(ctx, desired)
			if err != nil {
				return nil, err
			}
		}
		if err := c.addMissingProperties(ctx, &stored, desired); err != nil {
			return nil, err
		}

		exactProp := exactBaseURL.Name
		if desired.Class == FAQs {
			exactProp = faqBaseURL.Name
		}
		tokenized := propertyWithTokenization(stored, exactProp, "field")
		c.rememberSchema(stored, tokenized && (desired.Class == FAQs || stored.Description == exactMarker))
		if tokenized && existed && desired.Class != FAQs {
			backfill = append(backfill, desired.Class)
		}
	}
	return backfill, nil
}

func (c *Client) createCollection(ctx context.Context, desired collectionSchema) (collectionSchema, bool, error) {
	desired.VectorConfig = defaultVector
	var stored collectionSchema
	if err := c.request(ctx, http.MethodPost, "/v1/schema", desired, &stored); err != nil {
		// Another Pyris can initialize the same collection between the read and create.
		if getErr := c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, &stored); getErr != nil {
			return collectionSchema{}, false, fmt.Errorf("create %s: %w", desired.Class, err)
		}
		return stored, true, nil
	}
	return stored, false, nil
}

func (c *Client) addMissingProperties(ctx context.Context, stored *collectionSchema, desired collectionSchema) error {
	changed := false
	for _, p := range desired.Properties {
		if _, found := findProperty(*stored, p.Name); found {
			continue
		}
		changed = true
		err := c.request(ctx, http.MethodPost, "/v1/schema/"+desired.Class+"/properties", p, nil)
		if err == nil {
			continue
		}
		var current collectionSchema
		if readErr := c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, &current); readErr == nil {
			if _, found := findProperty(current, p.Name); found {
				continue
			}
		}
		return fmt.Errorf("add %s.%s: %w", desired.Class, p.Name, err)
	}
	if changed {
		return c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, stored)
	}
	return nil
}

// EnsureFAQs also handles the FAQ collection being removed while Pyris is
// running. A subsequent Artemis push creates it again.
func (c *Client) EnsureFAQs(ctx context.Context) error {
	var stored collectionSchema
	err := c.request(ctx, http.MethodGet, "/v1/schema/"+FAQs, nil, &stored)
	if statusIs(err, http.StatusNotFound) {
		stored, _, err = c.createCollection(ctx, schemas[len(schemas)-1])
	}
	if err != nil {
		return err
	}
	if err := c.addMissingProperties(ctx, &stored, schemas[len(schemas)-1]); err != nil {
		return err
	}
	c.rememberSchema(stored, propertyWithTokenization(stored, faqBaseURL.Name, "field"))
	return nil
}

func (c *Client) HasCollection(ctx context.Context, collection string) (bool, error) {
	err := c.request(ctx, http.MethodGet, "/v1/schema/"+collection, nil, nil)
	if statusIs(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) rememberSchema(schema collectionSchema, exact bool) {
	c.schemasMu.Lock()
	defer c.schemasMu.Unlock()
	c.exact[schema.Class] = exact
	_, c.namedDefault[schema.Class] = schema.VectorConfig["default"]
}

// InstanceFilter selects candidate rows. Callers must also compare the stored
// base_url when processing legacy collections whose filter is word-tokenized.
func (c *Client) InstanceFilter(collection, artemisURL string) Filter {
	if collection != FAQs && c.InstanceExact(collection) {
		return Equal(exactBaseURL.Name, artemisURL)
	}
	return Equal(baseURL.Name, artemisURL)
}

func (c *Client) InstanceExact(collection string) bool {
	c.schemasMu.RLock()
	defer c.schemasMu.RUnlock()
	return c.exact[collection]
}

func (c *Client) FAQBaseURLExact() bool {
	return c.InstanceExact(FAQs)
}

func findProperty(schema collectionSchema, name string) (schemaProperty, bool) {
	for _, p := range schema.Properties {
		if p.Name == name {
			return p, true
		}
	}
	return schemaProperty{}, false
}

func propertyWithTokenization(schema collectionSchema, name, tokenization string) bool {
	p, found := findProperty(schema, name)
	return found && p.Tokenization == tokenization
}

func (c *Client) backfill(collections []string) {
	for _, collection := range collections {
		if err := c.backfillCollection(c.ctx, collection); err != nil && c.ctx.Err() == nil {
			slog.Warn("Weaviate exact instance filter backfill failed", "collection", collection, "error", err)
		}
	}
}

func (c *Client) backfillCollection(ctx context.Context, collection string) error {
	collapses := false
	spellings := make(map[string]string)
	err := c.Scan(ctx, collection, []string{baseURL.Name, exactBaseURL.Name}, func(row Hit) error {
		artemisURL, _ := row.Properties[baseURL.Name].(string)
		if artemisURL == "" {
			return nil
		}
		normalized := strings.TrimRight(strings.ToLower(artemisURL), "/")
		if prior, ok := spellings[normalized]; ok && prior != artemisURL {
			collapses = true
		}
		spellings[normalized] = artemisURL
		if row.Properties[exactBaseURL.Name] == artemisURL {
			return nil
		}
		err := c.Patch(ctx, collection, row.ID, map[string]any{exactBaseURL.Name: artemisURL})
		if statusIs(err, http.StatusNotFound) {
			return nil // The object was removed during the migration.
		}
		return err
	})
	if err != nil {
		return err
	}
	if collapses {
		slog.Warn("Weaviate collection has instance URLs that differ only by case or trailing slash", "collection", collection)
		return nil
	}

	var current map[string]json.RawMessage
	path := "/v1/schema/" + collection
	if err := c.request(ctx, http.MethodGet, path, nil, &current); err != nil {
		return err
	}
	marker, _ := json.Marshal(exactMarker)
	if string(current["description"]) != string(marker) {
		current["description"] = marker
		if err := c.request(ctx, http.MethodPut, path, current, nil); err != nil {
			return err
		}
	}
	c.schemasMu.Lock()
	c.exact[collection] = true
	c.schemasMu.Unlock()
	return nil
}
