package vector

// This file defines the collections and their properties. All of it is stored
// in existing databases, including the descriptions.

import "encoding/json"

// Names of the collections.
const (
	// Lectures contains the text of slides. A slide with much text has several
	// rows.
	Lectures = "Lectures"
	// LectureTranscriptions contains what is said in a video, in pieces with a
	// start and an end time.
	LectureTranscriptions = "LectureTranscriptions"
	// LectureUnitSegments contains one summary for each slide, together with
	// what was said about it. A video without slides has a single one.
	LectureUnitSegments = "LectureUnitSegments"
	// LectureUnits contains one row for each lecture unit with its names, its
	// visibility and the state of its ingestion.
	LectureUnits = "LectureUnits"
	// FAQs contains one row for each FAQ of a course.
	FAQs = "Faqs"
)

// schemaProperty is a property of a collection in the JSON form of Weaviate.
type schemaProperty struct {
	Name string `json:"name"`
	// DataType has one entry. It is a basic type or the name of another
	// collection.
	DataType    []string `json:"dataType"`
	Description string   `json:"description,omitempty"`
	// Tokenization is "field" for a text that is matched as a whole. Empty
	// means that Weaviate splits it into words.
	Tokenization string `json:"tokenization,omitempty"`
	// IndexSearchable allows keyword search in the property.
	IndexSearchable bool `json:"indexSearchable"`
}

// collectionSchema is a collection in the JSON form of Weaviate.
type collectionSchema struct {
	Class       string           `json:"class"`
	Description string           `json:"description,omitempty"`
	Properties  []schemaProperty `json:"properties"`
	// VectorConfig contains the vectors by name. It is empty for old
	// collections with a vector without a name.
	VectorConfig map[string]json.RawMessage `json:"vectorConfig,omitempty"`
}

// property returns a property for filters and results. Keyword search does not
// look at it.
func property(name, dataType, description string) schemaProperty {
	return schemaProperty{Name: name, DataType: []string{dataType}, Description: description}
}

// searchableText returns a text property that keyword search can use.
func searchableText(name, description string) schemaProperty {
	created := property(name, "text", description)
	created.IndexSearchable = true
	return created
}

// Properties that several collections have.
var (
	// courseID is the ID of the course in Artemis. Together with lectureID,
	// unitID and the address of the installation it says to whom a row belongs.
	courseID = property("course_id", "int", "The ID of the course")
	// lectureID is the ID of the lecture in Artemis.
	lectureID = property("lecture_id", "int", "The ID of the lecture")
	// unitID is the ID of the lecture unit in Artemis.
	unitID = property("lecture_unit_id", "int", "The ID of the lecture unit")
	// pageNumber is the position of the slide in the file, starting at 1. Rows
	// of a video contain the printed number instead.
	pageNumber = property("page_number", "int", "The page number of the slide")
	// displayNumber is the number that is printed on the slide.
	displayNumber = property("display_page_number", "int", "Page number displayed on slide (extracted), -1 if not found")
	// courseName is stored with lecture units and FAQs.
	courseName = property("course_name", "text", "The name of the course")
	// courseLanguage is an ISO 639-1 code.
	courseLanguage = property("course_language", "text", "The language of the course")
	// baseURL is the address of the Artemis installation exactly as it was
	// sent.
	baseURL = property("base_url", "text", "The base URL of the website where the lecture unit is hosted")
	// exactBaseURL is a copy of baseURL that is matched as a whole.
	exactBaseURL = schemaProperty{
		Name: "base_url_exact", DataType: []string{"text"}, Tokenization: "field",
		Description: "The base URL of the Artemis instance, matched exactly",
	}
	// faqBaseURL is matched as a whole, so the FAQs need no copy.
	faqBaseURL = schemaProperty{
		Name: "base_url", DataType: []string{"text"}, Tokenization: "field",
		Description: "The base URL of the Artemis instance the FAQ belongs to",
	}
	// runID is different for each ingestion. Rows of a complete ingestion all
	// have the same one.
	runID = property("ingestion_run_id", "text", "Id of the ingestion run that wrote this row; rows of other runs are swept after a successful write")
)

// schemas contains all collections. The FAQs must be the last entry,
// [Client.EnsureFAQCollection] relies on it.
var schemas = []collectionSchema{
	{
		Class: Lectures, Description: exactURLMarker,
		Properties: []schemaProperty{
			courseID, courseLanguage, lectureID, unitID,
			searchableText("page_text_content", "The content of the lecture slide"),
			pageNumber, displayNumber, baseURL, exactBaseURL,
			property("attachment_version", "int", "The version of the page"),
			property("hidden_until", "date", "UTC timestamp until which this slide is hidden from student-level retrieval"),
			runID,
		},
	},
	{
		Class: LectureTranscriptions, Description: exactURLMarker,
		Properties: []schemaProperty{
			courseID, lectureID, property("language", "text", "The language of the text"),
			property("segment_start_time", "number", "The start time of the segment"),
			property("segment_end_time", "number", "The end time of the segment"),
			unitID, pageNumber,
			searchableText("segment_text", "The transcription of the segment"),
			searchableText("segment_summary", "The summary of the text of the segment"),
			baseURL, exactBaseURL,
			property("content_fingerprint", "text", "Fingerprint of the source content this row was derived from, stamped verbatim as sent by Artemis"),
			runID,
		},
	},
	{
		Class: LectureUnitSegments, Description: exactURLMarker,
		Properties: []schemaProperty{
			courseID, lectureID, unitID, pageNumber, displayNumber,
			searchableText("segment_summary", "The summary of the transcription and the lecture content of the segment"),
			baseURL, exactBaseURL,
			property("hidden_until", "date", "UTC timestamp until which this slide-backed summary is hidden"),
			property("content_fingerprint", "text", "Fingerprint of the source content this summary was derived from, stamped verbatim as sent by Artemis"),
			property("transcriptions", LectureTranscriptions, ""), property("slides", Lectures, ""),
		},
	},
	{
		Class: LectureUnits, Description: exactURLMarker,
		Properties: []schemaProperty{
			courseID, courseName, property("course_description", "text", "The description of the course"), courseLanguage,
			lectureID, property("lecture_name", "text", "The name of the lecture"), unitID,
			property("lecture_unit_name", "text", "The name of the lecture unit"),
			property("lecture_unit_link", "text", "The link to the lecture unit"),
			property("video_link", "text", "The link to the video of the lecture unit"),
			baseURL, exactBaseURL,
			searchableText("lecture_unit_summary", "The summary of the lecture unit"),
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
			courseID, courseName, property("course_description", "text", "The description of the course"), courseLanguage,
			property("faq_id", "int", "The ID of the FAQ"),
			searchableText("question_title", "The title of the FAQ"),
			searchableText("question_answer", "The answer of the FAQ"),
			faqBaseURL,
			property("content_fingerprint", "text", "Fingerprint of the FAQ content, computed by Artemis and reported back by the FAQ census"),
		},
	},
}

// defaultVector is the vector of a new collection. Weaviate does not compute
// vectors itself. They are compared by the angle between them.
var defaultVector = map[string]json.RawMessage{
	"default": json.RawMessage(`{"vectorizer":{"none":{}},"vectorIndexType":"hnsw","vectorIndexConfig":{"distance":"cosine"}}`),
}

// hasTokenization reports whether a collection has this property with this
// tokenization.
func hasTokenization(schema collectionSchema, name, tokenization string) bool {
	stored, found := findProperty(schema, name)
	return found && stored.Tokenization == tokenization
}
