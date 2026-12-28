package search

// This file tests all searches with a real database and a small model provider.
// It only runs in Docker, see integration/compose.yml.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/entity"
	"github.com/ls1intum/Pyris/internal/search/intent"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// IDs of the content in the tests. They are larger than 32 bits, because the
// IDs of Artemis can be.
const (
	// testCourseID is the course of the user. The next number is a course that
	// the user may not see.
	testCourseID = 1<<31 + 73
	// testLectureID is the only lecture.
	testLectureID = 1<<31 + 93
	// testUnitID is the first lecture unit. The numbers after it are further
	// units.
	testUnitID = 1<<31 + 103
)

// fixedIntent replaces the classifier by a fixed result.
type fixedIntent intent.Intent

// Classify returns the fixed result.
func (i fixedIntent) Classify(context.Context, string) intent.Intent { return intent.Intent(i) }

// WarmUp does nothing.
func (i fixedIntent) WarmUp(context.Context) {}

// Close does nothing.
func (i fixedIntent) Close() error { return nil }

// legacyOwnerFilter is a database whose filters are not exact, like those of an
// old collection. The search has to compare the owner of each row itself.
type legacyOwnerFilter struct{ *vector.Client }

// InstanceFilter returns the filter that is split into words.
func (d legacyOwnerFilter) InstanceFilter(_, baseURL string) vector.Filter {
	return vector.Equal("base_url", baseURL)
}

// TestSearchWeaviate protects what users can see and that the right models are
// asked. Its parts cover the rights of students and staff, hidden slides and
// videos, installations with similar addresses, local models, the messages of a
// global search, and long recordings.
func TestSearchWeaviate(t *testing.T) {
	rawHTTP := os.Getenv("PYRIS_TEST_SEARCH_WEAVIATE_PORT")
	if rawHTTP == "" {
		t.Skip("set PYRIS_TEST_SEARCH_WEAVIATE_PORT and PYRIS_TEST_SEARCH_WEAVIATE_GRPC_PORT for an isolated test database")
	}
	parsePort := func(raw string) int {
		t.Helper()
		port, err := strconv.Atoi(raw)
		if err != nil || port <= 0 || port > 65535 {
			t.Fatalf("invalid Weaviate test port %q", raw)
		}
		return port
	}
	cfg := config.Defaults()
	cfg.Weaviate = config.Weaviate{Host: "127.0.0.1", Port: parsePort(rawHTTP), GRPCPort: parsePort(os.Getenv("PYRIS_TEST_SEARCH_WEAVIATE_GRPC_PORT"))}
	db := vector.New(cfg.Weaviate, nil)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	owner := "https://artemis-" + uuid.NewString() + ".invalid"
	foreign := strings.Replace(owner, "https://", "https://foreign.", 1)
	fixture := writeCourseFixture(t, db, owner, foreign)
	provider := newFakeProvider(t)
	providerServer := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(providerServer.Close)
	configureTestModels(&cfg, providerServer.URL)
	shared := New(&cfg, db, llm.New(&cfg, providerServer.Client()))
	t.Cleanup(func() { _ = shared.Close() })
	shared.intent = fixedIntent(intent.TriggerAI)

	t.Run("lectures honor course scope, staff release access and physical slide positions", func(t *testing.T) {
		allowed := []int{testCourseID, testCourseID + 1}
		request := api.LectureSearchRequestDTO{
			ArtemisBaseUrl: owner, Query: "stack", CourseIds: api.Ptr(allowed),
			ExcludeCourseIds: api.Ptr([]int{testCourseID + 1}),
			AccessContext:    &api.AccessContext{CourseIds: api.Ptr(allowed)},
		}
		hits, err := shared.SearchLectures(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		slide := findResult(hits, fixture.displayPageSnippet)
		if slide == nil || slide.Course.Id != testCourseID || slide.Lecture.Id != testLectureID || slide.LectureUnit.Id != testUnitID ||
			slide.LectureUnit.PageNumber != 2 || slide.LectureUnit.SourceType != "lecture_unit_slide_video" ||
			slide.LectureUnit.QueryParams["timestamp"] != 10.4 || slide.LectureUnit.Link != fmt.Sprintf("/courses/%d/lectures/%d", testCourseID, testLectureID) {
			t.Fatalf("display page did not resolve to the 64-bit deck position: %#v", slide)
		}
		assertNoPrivateText(t, hits, fixture)
		if hit := findResult(hits, fixture.overlaySnippet); hit == nil || hit.LectureUnit.SourceType != "lecture_unit_slide" {
			t.Fatalf("slide with hidden overlay exposed its associated video: %#v", hit)
		}

		request.AccessContext.StaffCourseIds = api.Ptr([]int{testCourseID})
		hits, err = shared.SearchLectures(t.Context(), request)
		if err != nil || findResult(hits, fixture.unreleasedSnippet) == nil || findResult(hits, fixture.hiddenSnippet) != nil {
			t.Fatalf("staff release bypass or absolute slide hiding wrong: %#v, %v", hits, err)
		}

		request.AccessContext.Unrestricted = api.Ptr(true)
		request.CourseIds = nil
		hits, err = shared.SearchLectures(t.Context(), request)
		if err != nil || findResult(hits, fixture.excludedSnippet) != nil || findResult(hits, fixture.hiddenSnippet) != nil {
			t.Fatalf("unrestricted search did not honor course exclusion and slide hiding: %#v, %v", hits, err)
		}
		before := provider.embeds.Load()
		request.CourseIds = api.Ptr([]int{})
		hits, err = shared.SearchLectures(t.Context(), request)
		if err != nil || len(hits) != 0 || provider.embeds.Load() != before {
			t.Fatalf("empty scope did not short circuit: %#v, %v", hits, err)
		}
	})

	t.Run("word-tokenized fallback cannot mix instances or reveal hidden context", func(t *testing.T) {
		legacy := New(&cfg, db, llm.New(&cfg, providerServer.Client()))
		t.Cleanup(func() { _ = legacy.Close() })
		legacy.db = legacyOwnerFilter{db}
		scope := material.Scope{BaseURL: owner, CourseID: testCourseID, LectureID: api.Ptr(testLectureID)}
		if !legacy.HasLectures(t.Context(), scope) || !legacy.HasFAQs(t.Context(), scope) {
			t.Fatal("owned lecture or FAQ tool was unavailable")
		}
		if language, err := legacy.CourseMaterialLanguage(t.Context(), scope); language != "de" || err != nil {
			t.Fatalf("course material language = %q, %v", language, err)
		}
		absent := material.Scope{BaseURL: owner, CourseID: testCourseID + 2}
		if legacy.HasLectures(t.Context(), absent) || legacy.HasFAQs(t.Context(), absent) {
			t.Fatal("foreign content enabled tools for an empty course")
		}
		before := provider.embeds.Load()
		content, err := legacy.RetrieveLecture(t.Context(), scope, "stack", true)
		if err != nil {
			t.Fatal(err)
		}
		if provider.embeds.Load()-before != 1 || len(content.PageChunks) == 0 || len(content.Segments) == 0 || len(content.Transcriptions) == 0 {
			t.Fatalf("retrieval should share one embedding and return all lanes: %#v", content)
		}
		rendered := citation.FormatLectureContent(content, nil)
		if !strings.Contains(rendered, "Page: 7, point-out id: 2") ||
			strings.Contains(rendered, fixture.foreignText) || strings.Contains(rendered, fixture.overlayTranscript) {
			t.Fatalf("unsafe or malformed lecture tool output:\n%s", rendered)
		}
		current, err := legacy.ContentAt(t.Context(), scope,
			[]material.SlidePosition{{LectureUnitID: testUnitID, Page: 2}, {LectureUnitID: testUnitID + 1, Page: 1}, {LectureUnitID: testUnitID + 2, Page: 4}},
			[]material.VideoPosition{{LectureUnitID: testUnitID, Timestamp: 20}, {LectureUnitID: testUnitID + 2, Timestamp: 20}})
		if err != nil || len(current.PageChunks) != 1 || len(current.Transcriptions) != 1 ||
			current.Transcriptions[0].Text != fixture.nextTranscript || current.PageChunks[0].Text != fixture.pageText {
			t.Fatalf("half-open timestamp or context visibility regression: %#v, %v", current, err)
		}
		quizMaterial, err := legacy.QuizMaterial(t.Context(), scope)
		if err != nil || !strings.Contains(quizMaterial, fixture.pageText) || strings.Contains(quizMaterial, fixture.foreignText) ||
			strings.Contains(quizMaterial, fixture.hiddenSnippet) || strings.Contains(quizMaterial, fixture.unreleasedSnippet) {
			t.Fatalf("MCQ material visibility regression: %q, %v", quizMaterial, err)
		}
		faqs, err := legacy.RetrieveFAQs(t.Context(), scope, "Deadline", 10, .9, true)
		if err != nil || len(faqs) != 1 || faqs[0].FAQID != testUnitID || faqs[0].QuestionAnswer != fixture.faqAnswer {
			t.Fatalf("FAQ search did not return only owned records: %#v, %v", faqs, err)
		}
		faqs, err = legacy.RetrieveFAQs(t.Context(), scope, "", 10, .75, false)
		if err != nil || len(faqs) != 1 || faqs[0].FAQID != testUnitID {
			t.Fatalf("unranked FAQ consistency input = %#v, %v", faqs, err)
		}
	})

	t.Run("incompatible local FAQ vectors use keywords without sending the question to another model", func(t *testing.T) {
		split := config.Defaults()
		configureTestModels(&split, providerServer.URL)
		split.LLMConfiguration["faq_ingestion_pipeline"] = map[string]map[string]config.RoleModels{
			"default": {"embedding": {Cloud: "embedding", Local: "embedding"}},
		}
		split.LLMConfiguration["faq_retrieval_pipeline"]["default"]["embedding"] = config.RoleModels{Cloud: "embedding", Local: "different"}
		split.Models["different"] = config.Model{ID: "different", Model: "different-vector-space", Type: "openai_embedding", BaseURL: providerServer.URL}
		service := New(&split, db, llm.New(&split, providerServer.Client()))
		t.Cleanup(func() { _ = service.Close() })
		before := provider.embeds.Load()
		scope := material.Scope{BaseURL: owner, CourseID: testCourseID}
		faqs, err := service.RetrieveFAQs(t.Context(), scope, "Deadline", 10, .9, true)
		if err != nil || len(faqs) != 1 || faqs[0].QuestionAnswer != fixture.faqAnswer || provider.embeds.Load() != before {
			t.Fatalf("local keyword fallback returned %#v, error %v, embedding calls %d", faqs, err, provider.embeds.Load()-before)
		}
		if _, err := service.RetrieveFAQs(t.Context(), scope, "Deadline", 10, .9, false); err != nil || provider.embeds.Load() != before+1 {
			t.Fatalf("shared FAQ index lost hybrid search: %v", err)
		}
	})

	for _, mismatch := range []bool{false, true} {
		t.Run(fmt.Sprintf("local search avoids cloud providers (incompatible index=%t)", mismatch), func(t *testing.T) {
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("local query reached the cloud provider at %s", r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
			}))
			t.Cleanup(cloud.Close)
			local := newFakeProvider(t)
			close(local.partial)
			campus := httptest.NewServer(http.HandlerFunc(local.handle))
			t.Cleanup(campus.Close)
			separated := config.Defaults()
			separated.GlobalSearchRerankResultsList = true
			configureTestModels(&separated, cloud.URL)
			// Named models may be served at two different endpoints. Only one has the user's consent.
			for _, name := range []string{"embedding", "reranker", "answer"} {
				model := separated.Models[name]
				model.ID, model.BaseURL = "local-"+name, campus.URL
				separated.Models[model.ID] = model
				for _, variants := range separated.LLMConfiguration {
					variants["default"][name] = config.RoleModels{Cloud: name, Local: model.ID}
				}
			}
			// With no separate global reranker the configured lecture reranker must also stay local.
			delete(separated.LLMConfiguration[globalPipeline]["default"], "reranker")
			indexID := "embedding"
			if mismatch {
				indexID = "other"
				separated.Models[indexID] = config.Model{ID: indexID, Model: "incompatible"}
			}
			separated.LLMConfiguration["transcription_ingestion_pipeline"] = map[string]map[string]config.RoleModels{
				"default": {"embedding": {Cloud: indexID, Local: indexID}},
			}
			service := New(&separated, db, llm.New(&separated, campus.Client()))
			service.intent = fixedIntent(intent.TriggerAI)
			t.Cleanup(func() { _ = service.Close() })
			scope := material.Scope{BaseURL: owner, CourseID: testCourseID}
			content, err := service.RetrieveLecture(t.Context(), scope, "Stacks", true)
			if err != nil || len(content.PageChunks) == 0 || len(content.Segments) == 0 {
				t.Fatalf("local chat retrieval: %v, %#v", err, content)
			}
			reranks := local.reranks.Load()
			query := api.LectureSearchRequestDTO{ArtemisBaseUrl: owner, Query: "Stacks", CourseIds: api.Ptr([]int{testCourseID}), Selection: api.Ptr(api.LOCALAI)}
			hits, err := service.SearchLectures(t.Context(), query)
			if err != nil || len(hits) == 0 || local.reranks.Load() <= reranks {
				t.Fatalf("missing local search or reranking: %v, %#v", err, hits)
			}
			assertNoPrivateText(t, hits, fixture)
			reranks = local.reranks.Load()
			result, err := service.AnswerGlobalSearch(t.Context(), api.GlobalSearchRequestDTO{
				Query: query.Query, CourseIds: query.CourseIds,
				Settings: api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: owner, Selection: api.Ptr("LOCAL_AI"), StreamResponse: api.Ptr(true)},
				EntityCandidates: api.Ptr([]api.EntityCandidateDTO{{
					EntityType: "faq", EntityId: api.Ptr(testUnitID), CourseId: api.Ptr(testCourseID),
					CourseName: api.Ptr("Algorithms"), Title: api.Ptr("Stacks"), Description: api.Ptr("Stacks use LIFO order."),
				}}),
			}, &recordingReporter{})
			if err != nil || len(result["sources"].([]api.LectureSearchResultDTO)) == 0 || local.chats.Load() != 1 || local.reranks.Load() <= reranks {
				t.Fatalf("missing local search answer or reranking: %v, %#v", err, result)
			}
			want := int32(3)
			if mismatch {
				want = 0
			}
			if got := local.embeds.Load(); got != want {
				t.Fatalf("expected %d local embedding requests, got %d", want, got)
			}
		})
	}

	t.Run("global stages, streamed answer, citation order and token accounting", func(t *testing.T) {
		request := api.GlobalSearchRequestDTO{
			Query: "how does a stack operate?", CourseIds: api.Ptr([]int{testCourseID}),
			Settings: api.PipelineExecutionSettingsDTO{
				ArtemisBaseUrl: owner, Selection: api.Ptr("LOCAL_AI"), StreamResponse: api.Ptr(true),
			},
			EntityCandidates: api.Ptr([]api.EntityCandidateDTO{{
				EntityType: "faq", EntityId: api.Ptr(testUnitID), CourseId: api.Ptr(testCourseID),
				CourseName: api.Ptr("Algorithms"), Title: api.Ptr("FAQ about stacks"), Description: api.Ptr("A stack uses LIFO order."),
			}}),
		}
		receiver := newCallbackReceiver(t, provider.partial)
		settings := request.Settings
		settings.ArtemisBaseUrl, settings.RunId, settings.AuthenticationToken = receiver.URL, api.Ptr("search-run"), api.Credential("test-callback")
		reporter := callback.NewSender(t.Context(), receiver.Client(), callback.PipelineGlobalSearch, settings, nil)
		fields, err := shared.AnswerGlobalSearch(t.Context(), request, reporter)
		if !reporter.Finish(fields, err) || err != nil {
			t.Fatalf("global search failed: %v", err)
		}
		terminal := receiver.terminal()
		if terminal.RunState != "FINISHED" || terminal.Answer == nil || *terminal.Answer != "See the FAQ.[1] A stack is LIFO.[2]" ||
			!slices.Equal(terminal.CitationSourceTypes, []string{"entity", "lecture"}) ||
			len(terminal.Sources) != 1 || len(terminal.EntitySources) != 1 || len(terminal.Tokens) != 1 ||
			terminal.Tokens[0].PipelineID != globalAnswerBilling ||
			terminal.Tokens[0].NumOutputTokens != 11 {
			t.Fatalf("incorrect terminal search frame: %#v", terminal)
		}
		if terminal.EntitySources[0].EntityID == nil || *terminal.EntitySources[0].EntityID != testUnitID {
			t.Fatalf("entity identity was lost in the callback: %#v", terminal.EntitySources)
		}
		if !slices.Equal(receiver.stages(), []string{"searching", "ranking", "found", "generating"}) ||
			!provider.sawLocal.Load() || !provider.sawInstruction.Load() || !receiver.sawPartial() {
			t.Fatalf("missing stage, local model, instruction or stream event: stages=%v", receiver.stages())
		}
	})

	t.Run("navigation and explicit empty scope skip answer generation", func(t *testing.T) {
		nav := New(&cfg, db, llm.New(&cfg, providerServer.Client()))
		t.Cleanup(func() { _ = nav.Close() })
		nav.intent = fixedIntent(intent.SkipAI)
		settings := api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: owner}
		request := api.GlobalSearchRequestDTO{Query: "stack", CourseIds: api.Ptr([]int{testCourseID}), Settings: settings}
		before := provider.chats.Load()
		fields, err := nav.AnswerGlobalSearch(t.Context(), request, &recordingReporter{})
		if err != nil || fields["answer"].(*string) != nil || len(fields["sources"].([]api.LectureSearchResultDTO)) == 0 ||
			provider.chats.Load() != before {
			t.Fatalf("navigation result = %#v, %v", fields, err)
		}
		request.SearchesNothing = api.Ptr(true)
		beforeEmbeds := provider.embeds.Load()
		fields, err = nav.AnswerGlobalSearch(t.Context(), request, &recordingReporter{})
		if err != nil || len(fields["sources"].([]api.LectureSearchResultDTO)) != 0 || provider.embeds.Load() != beforeEmbeds {
			t.Fatalf("explicit empty scope result = %#v, %v", fields, err)
		}
	})

	t.Run("a long recording without slides sends a bounded list to the reranker", func(t *testing.T) {
		key := material.UnitKey{BaseURL: owner, CourseID: testCourseID + 20, LectureID: testLectureID, LectureUnitID: testUnitID + 200}
		rows := func(count int, properties func(i int) map[string]any) []vector.Object {
			objects := make([]vector.Object, count)
			for i := range objects {
				fields := properties(i)
				fields["base_url"], fields["base_url_exact"] = key.BaseURL, key.BaseURL
				fields["course_id"], fields["lecture_id"], fields["lecture_unit_id"] = key.CourseID, key.LectureID, key.LectureUnitID
				objects[i] = vector.Object{ID: uuid.NewString(), Vector: []float32{1, 0, 0}, Properties: fields}
			}
			return objects
		}
		for collection, objects := range map[string][]vector.Object{
			vector.LectureUnits: rows(1, func(int) map[string]any { return map[string]any{"lecture_unit_name": "Recording"} }),
			vector.LectureTranscriptions: rows(60, func(i int) map[string]any {
				return map[string]any{"page_number": -1, "segment_start_time": float64(i), "segment_end_time": float64(i + 1), "segment_text": fmt.Sprint("Recording part ", i)}
			}),
			vector.LectureUnitSegments: rows(3, func(i int) map[string]any {
				fields := map[string]any{"page_number": -1}
				if i > 0 {
					fields["segment_summary"] = fmt.Sprint("Recording summary ", i)
				}
				return fields
			}),
		} {
			if err := db.Write(t.Context(), collection, objects); err != nil {
				t.Fatal(err)
			}
		}
		provider.documents.Store(0)
		content, err := shared.RetrieveLecture(t.Context(), material.Scope{BaseURL: owner, CourseID: key.CourseID}, "recording", false)
		if err != nil || len(content.Segments) != 2 || len(content.Transcriptions) != maxRerankedPassages {
			t.Fatalf("segments %d, transcripts %d, %v", len(content.Segments), len(content.Transcriptions), err)
		}
		if documents := provider.documents.Load(); documents < maxTranscriptRowsPerPage || documents > maxTranscriptRowsPerPage+maxRerankedPassages || provider.blankDocument.Load() {
			t.Fatalf("the reranker read up to %d documents, one without text: %t", documents, provider.blankDocument.Load())
		}
	})

	t.Run("a healthy slide lane does not mask a saturated hidden video lane", func(t *testing.T) {
		course := testCourseID + 10
		const query = "graph"
		properties := func(unit int, extra map[string]any) map[string]any {
			extra["base_url"], extra["base_url_exact"] = owner, owner
			extra["course_id"], extra["lecture_id"], extra["lecture_unit_id"] = course, testLectureID, unit
			return extra
		}
		write := func(collection string, fixtures []vector.Object) {
			t.Helper()
			if err := db.Write(t.Context(), collection, fixtures); err != nil {
				t.Fatal(err)
			}
		}
		var metadata, videoRows []vector.Object
		for i := range globalRowsPerCollection + 2 {
			id := testUnitID + i + 10
			info := properties(id, map[string]any{"lecture_name": "Graph", "lecture_unit_name": "Graph video"})
			relevant := []float32{0, 1, 0}
			text := "Graph visible transcript."
			if i != globalRowsPerCollection+1 {
				info["release_date"] = "2099-12-01T00:00:00Z"
				relevant = []float32{1, 0, 0}
				text = "Graph hidden transcript."
			}
			metadata = append(metadata, vector.Object{ID: uuid.NewString(), Properties: info, Vector: relevant})
			videoRows = append(videoRows, vector.Object{
				ID: uuid.NewString(), Vector: relevant, Properties: properties(id, map[string]any{
					"page_number": -1, "segment_start_time": 1.0, "segment_end_time": 10.0, "segment_text": text, "segment_summary": text,
				}),
			})
		}
		slideID := testUnitID + 100
		metadata = append(metadata, vector.Object{
			ID: uuid.NewString(), Vector: []float32{1, 0, 0},
			Properties: properties(slideID, map[string]any{"lecture_name": "Graph", "lecture_unit_name": "Graph slides"}),
		})
		write(vector.LectureUnits, metadata)
		write(vector.LectureTranscriptions, videoRows)
		write(vector.LectureUnitSegments, []vector.Object{{
			ID: uuid.NewString(), Vector: []float32{1, 0, 0},
			Properties: properties(slideID, map[string]any{"page_number": 1, "segment_summary": "Graph slide."}),
		}})
		withRanking := cfg
		withRanking.GlobalSearchRerankResultsList = true
		widening := New(&withRanking, db, llm.New(&withRanking, providerServer.Client()))
		t.Cleanup(func() { _ = widening.Close() })
		hits, err := widening.SearchLectures(t.Context(), api.LectureSearchRequestDTO{
			ArtemisBaseUrl: owner, Query: query, CourseIds: api.Ptr([]int{course}), Limit: api.Ptr(1),
		})
		if err != nil || len(hits) != 1 || hits[0].Snippet != "Graph visible transcript." {
			t.Fatalf("global recall dropped a visible hit beyond a hidden window: %#v, %v", hits, err)
		}
	})
}

// findResult returns the result with this text, or nil.
func findResult(hits []api.LectureSearchResultDTO, snippet string) *api.LectureSearchResultDTO {
	for _, hit := range hits {
		if hit.Snippet == snippet {
			return &hit
		}
	}
	return nil
}

// courseFixture contains the texts of the content that [writeCourseFixture]
// writes. The names say which rule applies to each.
type courseFixture struct {
	displayPageSnippet, overlaySnippet, unreleasedSnippet, hiddenSnippet, excludedSnippet string
	pageText, nextTranscript, overlayTranscript, foreignText, faqAnswer                   string
}

// assertNoPrivateText fails the test if a result comes from another course or
// installation, or is not visible for students.
func assertNoPrivateText(t *testing.T, hits []api.LectureSearchResultDTO, fixture courseFixture) {
	t.Helper()
	for _, hit := range hits {
		if hit.Course.Id != testCourseID || strings.Contains(hit.Snippet, fixture.foreignText) ||
			hit.Snippet == fixture.unreleasedSnippet || hit.Snippet == fixture.hiddenSnippet {
			t.Fatalf("student search returned inaccessible content: %#v", hit)
		}
	}
}

// writeCourseFixture writes the lectures and FAQs for the tests: a visible
// unit, an unreleased one, one with a hidden slide, a video, a course that is
// excluded, and the same IDs in the installation foreign.
func writeCourseFixture(t *testing.T, db *vector.Client, owner, foreign string) courseFixture {
	t.Helper()
	future := time.Date(2099, 2, 15, 16, 0, 0, 0, time.UTC).Format(time.RFC3339)
	fixture := courseFixture{
		displayPageSnippet: "Stacks keep objects in last-in first-out order.",
		overlaySnippet:     "Stacks have a pop operation.",
		unreleasedSnippet:  "Stacks advanced exercise before release.",
		hiddenSnippet:      "Stacks overlay answers that are hidden.",
		excludedSnippet:    "Stacks examples from the excluded course.",
		pageText:           "Stacks are LIFO data structures.",
		nextTranscript:     "The next displayed page explanation about stacks.",
		overlayTranscript:  "Stacks answer on the hidden overlay.",
		foreignText:        "STACKS FOREIGN INSTANCE MARKER",
		faqAnswer:          "The deadline is next Monday.",
	}
	seed := func(collection string, key material.UnitKey, properties map[string]any) {
		t.Helper()
		properties["base_url"], properties["course_id"] = key.BaseURL, key.CourseID
		if collection != vector.FAQs {
			properties["base_url_exact"], properties["lecture_id"], properties["lecture_unit_id"] = key.BaseURL, key.LectureID, key.LectureUnitID
		}
		err := db.Write(t.Context(), collection, []vector.Object{{ID: uuid.NewString(), Properties: properties, Vector: []float32{1, 0, 0}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	unit := func(key material.UnitKey, name string, release any) {
		values := map[string]any{
			"course_name": "Algorithms", "course_language": "de", "lecture_name": name,
			"lecture_unit_name": name + " unit",
		}
		if release != nil {
			values["release_date"] = release
		}
		seed(vector.LectureUnits, key, values)
	}
	slide := func(key material.UnitKey, physical, display int, text, summary string, hidden any) {
		body := func(contentType, content string) map[string]any {
			fields := map[string]any{"page_number": physical, "display_page_number": display, contentType: content}
			if hidden != nil {
				fields["hidden_until"] = hidden
			}
			return fields
		}
		seed(vector.Lectures, key, body("page_text_content", text))
		seed(vector.LectureUnitSegments, key, body("segment_summary", summary))
	}
	speech := func(key material.UnitKey, page int, start, end float64, text string) {
		seed(vector.LectureTranscriptions, key, map[string]any{
			"page_number": page, "segment_start_time": start, "segment_end_time": end,
			"segment_text": text, "segment_summary": text, "language": "en",
		})
	}
	released := material.UnitKey{BaseURL: owner, CourseID: testCourseID, LectureID: testLectureID, LectureUnitID: testUnitID}
	unreleased := material.UnitKey{BaseURL: owner, CourseID: testCourseID, LectureID: testLectureID, LectureUnitID: testUnitID + 1}
	overlay := material.UnitKey{BaseURL: owner, CourseID: testCourseID, LectureID: testLectureID, LectureUnitID: testUnitID + 2}
	video := material.UnitKey{BaseURL: owner, CourseID: testCourseID, LectureID: testLectureID, LectureUnitID: testUnitID + 3}
	excluded := material.UnitKey{BaseURL: owner, CourseID: testCourseID + 1, LectureID: testLectureID, LectureUnitID: testUnitID + 4}
	foreignUnit := material.UnitKey{BaseURL: foreign, CourseID: testCourseID, LectureID: testLectureID, LectureUnitID: testUnitID}
	otherCourse := material.UnitKey{BaseURL: foreign, CourseID: testCourseID + 2, LectureID: testLectureID, LectureUnitID: testUnitID + 5}
	unit(released, "Stacks", nil)
	unit(unreleased, "Unreleased", future)
	unit(overlay, "Overlay", nil)
	unit(video, "Video only", nil)
	unit(excluded, "Excluded", nil)
	unit(foreignUnit, fixture.foreignText, nil)
	unit(otherCourse, fixture.foreignText, nil)
	slide(released, 2, 7, fixture.pageText, fixture.displayPageSnippet, nil)
	slide(released, 6, 11, "Single word: Stacks", "Single word: Stacks", nil)
	slide(unreleased, 1, 1, fixture.unreleasedSnippet, fixture.unreleasedSnippet, nil)
	slide(overlay, 3, 15, "Stacks have a pop operation", fixture.overlaySnippet, nil)
	slide(overlay, 4, 15, fixture.hiddenSnippet, fixture.hiddenSnippet, future)
	slide(excluded, 1, 1, fixture.excludedSnippet, fixture.excludedSnippet, nil)
	slide(foreignUnit, 2, 7, fixture.foreignText, fixture.foreignText, nil)
	speech(released, 7, 10.4, 20, "Stack lecture excerpt before boundary.")
	speech(released, 7, 20, 35, fixture.nextTranscript)
	speech(overlay, 15, 10, 30, fixture.overlayTranscript)
	speech(video, -1, 15, 30, "Stack video-only passage.")
	speech(foreignUnit, 7, 1, 30, fixture.foreignText)
	for _, key := range []material.UnitKey{released, foreignUnit, otherCourse} {
		answer := fixture.faqAnswer
		if key.BaseURL == foreign {
			answer = fixture.foreignText
		}
		seed(vector.FAQs, key, map[string]any{"faq_id": testUnitID, "question_title": "Deadline", "question_answer": answer})
	}
	return fixture
}

// configureTestModels lets all models of cfg use endpoint.
func configureTestModels(cfg *config.Config, endpoint string) {
	cfg.LLMConfiguration = make(map[string]map[string]map[string]config.RoleModels)
	for _, pipeline := range []string{lecturePipeline, segmentPipeline, transcriptionPipeline, "faq_retrieval_pipeline", globalPipeline} {
		cfg.LLMConfiguration[pipeline] = map[string]map[string]config.RoleModels{"default": {
			"embedding": {Cloud: "embedding", Local: "embedding"},
			"reranker":  {Cloud: "reranker", Local: "reranker"},
			"answer":    {Cloud: "answer", Local: "local-answer"},
		}}
	}
	cfg.Models["embedding"] = config.Model{ID: "embedding", Model: "test-embedding", Type: "openai_embedding", BaseURL: endpoint, RetrievalInstruction: "lookup: "}
	cfg.Models["reranker"] = config.Model{ID: "reranker", Model: "test-reranker", Type: "vllm_rerank", BaseURL: endpoint, RerankPath: "/rerank"}
	cfg.Models["answer"] = config.Model{ID: "answer", Model: "test-cloud", Type: "openai_chat", BaseURL: endpoint}
	cfg.Models["local-answer"] = config.Model{ID: "local-answer", Model: "test-local", Type: "openai_chat", BaseURL: endpoint}
}

// fakeProvider plays the embedding model, the reranker and the answer model,
// and counts the requests.
type fakeProvider struct {
	t                      *testing.T
	embeds, chats, reranks atomic.Int32
	// documents is the largest number of documents in one request to the
	// reranker.
	documents                atomic.Int32 // The most documents in one rerank request.
	sawLocal, sawInstruction atomic.Bool
	blankDocument            atomic.Bool
	// partial is closed when Artemis has received the first draft. The provider
	// waits for it before it sends the rest of the answer, which proves that
	// the draft was not held back.
	partial chan struct{}
}

// newFakeProvider returns a provider without any request so far.
func newFakeProvider(t *testing.T) *fakeProvider {
	return &fakeProvider{t: t, partial: make(chan struct{})}
}

// handle answers a request. The answer cites the first card and the first slide
// of the prompt.
func (p *fakeProvider) handle(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var body struct {
		Input     []string
		Model     string
		Query     string
		Documents []string
		TopN      int `json:"top_n"`
		Stream    bool
		Messages  []struct{ Content string }
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		p.t.Error(err)
		http.Error(w, "bad fixture request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/embeddings":
		p.embeds.Add(1)
		if strings.HasPrefix(body.Input[0], "lookup: ") {
			p.sawInstruction.Store(true)
		}
		fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0,0]}]}`)
	case "/rerank":
		p.reranks.Add(1)
		for count := int32(len(body.Documents)); count > p.documents.Load(); {
			p.documents.CompareAndSwap(p.documents.Load(), count)
		}
		if slices.Contains(body.Documents, "") {
			p.blankDocument.Store(true)
		}
		type rank struct {
			Index int     `json:"index"`
			Score float64 `json:"relevance_score"`
		}
		ranks := make([]rank, min(body.TopN, len(body.Documents)))
		for i := range ranks {
			ranks[i] = rank{Index: i, Score: 1 - float64(i)/100}
			if body.Query == "graph" && strings.Contains(body.Documents[i], "visible transcript") {
				ranks[i].Score = 2
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": ranks})
	case "/chat/completions":
		p.chats.Add(1)
		if body.Model == "test-local" {
			p.sawLocal.Store(true)
		}
		cards, slides := 0, 0
		for _, line := range strings.Split(body.Messages[len(body.Messages)-1].Content, "\n") {
			var index int
			if _, err := fmt.Sscanf(line, "[%d]", &index); err != nil {
				continue
			}
			if strings.Contains(line, "Course information") {
				cards = index
			} else if slides == 0 {
				slides = index
			}
		}
		if cards == 0 || slides == 0 || !body.Stream {
			p.t.Errorf("global model did not receive lecture, entity and stream options: %#v", body)
			http.Error(w, "bad fixture", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		first := fmt.Sprintf("See the FAQ.[%d]", cards)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", first)
		w.(http.Flusher).Flush()
		select {
		case <-p.partial:
		case <-r.Context().Done():
			return
		case <-time.After(4 * time.Second):
			p.t.Error("first stream delta never reached the callback server")
		}
		rest := fmt.Sprintf(" A stack is LIFO.[%d]", slides)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\n", rest)
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":31,\"completion_tokens\":11}}\n\ndata: [DONE]\n\n")
	default:
		http.NotFound(w, r)
	}
}

// receivedFrame is a callback as Artemis reads it.
type receivedFrame struct {
	RunState, Stage, PartialResult string
	Answer                         *string
	Sources                        []api.LectureSearchResultDTO
	EntitySources                  []entity.Source
	CitationSourceTypes            []string
	Tokens                         []llm.Usage
}

// callbackReceiver plays Artemis and records the callbacks.
type callbackReceiver struct {
	*httptest.Server
	mu     sync.Mutex
	frames []receivedFrame
}

// newCallbackReceiver starts the server. It closes partial at the first draft.
func newCallbackReceiver(t *testing.T, partial chan struct{}) *callbackReceiver {
	receiver := &callbackReceiver{}
	var reported sync.Once
	receiver.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		if r.Method != http.MethodPost || r.URL.Path != "/api/iris/internal/pipelines/global-search/runs/search-run/status" ||
			r.Header.Get("Authorization") != "Bearer test-callback" {
			t.Errorf("unexpected global search callback request %s %s", r.Method, r.URL.Path)
		}
		var frame receivedFrame
		if err := json.NewDecoder(r.Body).Decode(&frame); err != nil {
			t.Error(err)
		}
		receiver.mu.Lock()
		receiver.frames = append(receiver.frames, frame)
		receiver.mu.Unlock()
		if frame.PartialResult != "" {
			reported.Do(func() { close(partial) })
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(receiver.Close)
	return receiver
}

// terminal returns the last callback.
func (r *callbackReceiver) terminal() receivedFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.frames[len(r.frames)-1]
}

// stages returns the reported stages in order.
func (r *callbackReceiver) stages() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var stages []string
	for _, frame := range r.frames {
		if frame.Stage != "" {
			stages = append(stages, frame.Stage)
		}
	}
	return stages
}

// sawPartial reports whether a draft was received.
func (r *callbackReceiver) sawPartial() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, frame := range r.frames {
		if frame.PartialResult != "" {
			return true
		}
	}
	return false
}

// recordingReporter is a [callback.Reporter] without a network.
type recordingReporter struct {
	stages []string
	deltas []string
	resets int
}

// Update records the stage and reports success.
func (r *recordingReporter) Update(fields callback.Fields) bool { r.Progress(fields); return true }

// Progress records the stage.
func (r *recordingReporter) Progress(fields callback.Fields) {
	if stage, ok := fields["stage"].(string); ok {
		r.stages = append(r.stages, stage)
	}
}

// AppendDraft records the text without cleaning it.
func (r *recordingReporter) AppendDraft(text string, _ func(string) string) {
	r.deltas = append(r.deltas, text)
}

// ResetDraft counts the calls.
func (r *recordingReporter) ResetDraft() { r.resets++ }

// Flush does nothing, because nothing is waiting.
func (r *recordingReporter) Flush() {}

// SendCommand reports that nothing happened.
func (r *recordingReporter) SendCommand(callback.Fields) (bool, error) { return false, nil }
