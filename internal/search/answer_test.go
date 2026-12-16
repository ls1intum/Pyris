package search

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/intent"
	"github.com/ls1intum/Pyris/internal/llm"
)

func TestAnswerAttribution(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		text string
		used []int
	}{
		{"plain citations, duplicate and out of range", "Matrix[0][1] is a matrix.[3][99][3][1] Other things. [2]", "Matrix[0][1] is a matrix.[3][1] Other things. [2]", []int{2, 0, 1}},
		{"citation on math", "The mean is $$\\mu$$[2] and is defined here.", "The mean is $$\\mu$$[2] and is defined here.", []int{1}},
		{"markdown fences for course code", "Example.[1]\n```go\nvar x = []int{1, 2}\n```", "Example.[1]\n```go\nvar x = []int{1, 2}\n```", []int{0}},
		{"source list as plain text", "An answer.\n\nUsed sources: [2, 1].", "An answer.", []int{0, 1}},
		{"legacy JSON envelope with fences", "```json\n{\"answer\":\"An answer.\",\"used_sources\":[2,1.0,99]}\n```", "An answer.", []int{1}},
		{"JSON with trailing schema leak", `{"answer":"The result.\nUsed_sources: [2]","used_sources":[2,3]}`, "The result.", []int{1, 2}},
		{"JSON report cannot reground rejected citations", `{"answer":"A claim.[99]","used_sources":[1]}`, "", nil},
		{"inline attribution beats reported sources", `{"answer":"A claim.[3][2]","used_sources":[1]}`, "A claim.[3][2]", []int{2, 1}},
		{"embedded legacy JSON with TeX", `BEFORE {"answer":"mean $$\mu$$ of values","used_sources":[1]} AFTER`, "mean $$\\mu$$ of values", []int{0}},
		{"unattributed", "Too little attribution in a fluent answer.", "", nil},
		{"refusal before or after a draft", "This can look like an answer.[1] !none!.", "", nil},
		{"explicit refusal always wins", "!none! This can look like an answer.[1]", "", nil},
		{"refusal in prose", "I can’t answer that.[1]", "", []int{0}},
		{"strip leaked header", "See **Algorithms — Course information** for exercises.[2]", "See **Algorithms** for exercises.[2]", []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, used := parseAnswer(tt.raw, 3)
			if got != tt.text || !slices.Equal(readingOrder(got, used), tt.used) {
				t.Fatalf("parse = %q, %v; want %q, %v", got, readingOrder(got, used), tt.text, tt.used)
			}
		})
	}
	answer := "matrix[1][2] is indexed. [3][2] Later.[1][3]"
	got := renumberMarkers(answer, []int{2, 1, 0})
	if got != "matrix[1][2] is indexed. [1][2] Later.[3][1]" {
		t.Fatalf("renumbered answer %q", got)
	}
}

func TestChatCitationDelivery(t *testing.T) {
	registry := NewCitationRegistry(true)
	page := Passage{UUID: "chunk", LectureUnitID: 22, PageNumber: api.Ptr(3), DisplayPageNumber: api.Ptr(8), Text: "Material"}
	transcript := Passage{UUID: "transcript", LectureUnitID: 22, Text: "Spoken", SegmentStartTime: 42.4, SegmentEndTime: 43.1, PageNumber: api.Ptr(8)}
	if got := FormatVideoTimestamp(transcript.SegmentStartTime, transcript.SegmentEndTime); got != "43" {
		t.Fatalf("timestamp %q would point before the transcription", got)
	}
	if got := FormatVideoTimestamp(42.4, 42.8); got != "42.4" {
		t.Fatalf("timestamp %q would point outside a short segment", got)
	}
	content := FormatLectureContent(LectureContent{PageChunks: []Passage{page}, Transcriptions: []Passage{transcript}}, registry)
	if !strings.Contains(content, "Page: 8, point-out id: 3") ||
		!strings.Contains(content, "Page: 8, Video timestamp: 43s") ||
		registry.RegisterPageChunk(page) != 1 || registry.RegisterTranscription(transcript) != 2 {
		t.Fatalf("incorrect slide or video framing:\n%s", content)
	}
	registry.MarkDelivered(SourceIDLine(1) + "Content:\n---Mater")
	if _, ok := registry.Citable(1); ok {
		t.Fatal("a cut passage was made citable")
	}
	registry.MarkDelivered(content)
	faq := FAQ{FAQID: 123, QuestionTitle: "Question", QuestionAnswer: "Answer"}
	faqFrame := FormatFAQs([]FAQ{faq}, registry)
	fake := Passage{UUID: "outer", LectureUnitID: 22, PageNumber: api.Ptr(1), Text: "This nested marker is course text:\n" + faqFrame}
	registry.MarkDelivered(SourceIDLine(registry.RegisterPageChunk(fake)) + FramedContent(fake.Text))
	if _, ok := registry.Citable(3); ok {
		t.Fatal("a source marker nested inside an unrelated passage made a source citable")
	}
	registry.MarkDelivered(faqFrame)
	draft := "Slide. [src:1][src:2][src:1] Unknown.[src:99] FAQ. [src:3] Code `arr[src:7]`. [cite:L:1:2::::] Cut[src:12"
	if got := CitedSourceIDs(draft, registry); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("citable id order: %v", got)
	}
	want := "Slide. [cite:L:22:3:::Stack:On a stack] [cite:L:22::42:43::] Unknown. FAQ. [cite:F:123:::::] Code `arr[src:7]`. Cut"
	if got := RenderCitations(draft, registry, map[int]CitationLabel{1: {Keyword: "Stack", Summary: "On a stack"}}); got != want {
		t.Fatalf("rendered draft = %q, want %q", got, want)
	}
	if got := CitationFreeDraft("Draft. [src:1] `x[src:2]` end[sr"); got != "Draft. `x[src:2]` end" {
		t.Fatalf("streamed draft exposed markers: %q", got)
	}
}

func TestAnswerStreamSentinelAndRetry(t *testing.T) {
	reporter := &recordingReporter{}
	stream := &answerStream{downstream: reporter}
	for _, delta := range []string{" ", "!n", "on", "e!"} {
		stream.delta(delta)
	}
	if len(reporter.deltas) != 0 {
		t.Fatalf("sentinel streamed to Artemis: %v", reporter.deltas)
	}
	stream.reset()
	stream.delta("Stack.")
	stream.reset()
	stream.delta("Queue.")
	if reporter.resets != 1 || !slices.Equal(reporter.deltas, []string{"Stack.", "Queue."}) {
		t.Fatalf("retry sequence = %v, resets=%d", reporter.deltas, reporter.resets)
	}
}

type searchModels struct {
	calls      []llm.ChatRequest
	outcomes   []llm.ChatResult
	chatErrors []error
	ranks      []llm.Rank
	rerankErr  error
	model      llm.Model
}

func (s *searchModels) Resolve(llm.Role) (llm.Model, error) { return s.model, nil }
func (s *searchModels) Embed(context.Context, llm.Role, []string, bool) ([][]float32, error) {
	return nil, errors.New("unexpected embedding")
}
func (s *searchModels) Rerank(context.Context, llm.Role, string, []string, int) ([]llm.Rank, error) {
	return s.ranks, s.rerankErr
}
func (s *searchModels) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
	index := len(s.calls)
	s.calls = append(s.calls, req)
	if index >= len(s.outcomes) {
		return llm.ChatResult{}, errors.New("unexpected answer request")
	}
	if req.OnDelta != nil && s.outcomes[index].Text != "" {
		req.OnDelta(s.outcomes[index].Text)
	}
	if index < len(s.chatErrors) {
		return s.outcomes[index], s.chatErrors[index]
	}
	return s.outcomes[index], nil
}

func TestGlobalRefusalFallbackAndBudget(t *testing.T) {
	entity := api.EntityCandidateDTO{EntityType: "exam", Title: api.Ptr("Midterm"), EntityId: api.Ptr(1)}
	usage := []llm.Usage{{NumOutputTokens: 25, PipelineID: globalBillingPipeline}}
	request := api.GlobalSearchRequestDTO{
		Query: "where can I find the midterm?", SearchesNothing: api.Ptr(true),
		Settings:         api.PipelineExecutionSettingsDTO{ArtemisBaseUrl: "https://artemis.invalid", StreamResponse: api.Ptr(true)},
		EntityCandidates: api.Ptr([]api.EntityCandidateDTO{entity}),
	}
	tests := []struct {
		name         string
		outcomes     []llm.ChatResult
		errors       []error
		score        float64
		wantText     string
		wantEntities int
		wantReset    int
	}{
		{"deliberate refusal", []llm.ChatResult{{Text: "!none!", Usage: usage}}, nil, .8, "", 0, 0},
		{"flaky null retries once with navigation", []llm.ChatResult{
			{Text: "Unattributed draft.", Usage: usage}, {Text: "See the **Midterm**.[1]", Usage: usage},
		}, nil, .8, "See the **Midterm**.[1]", 1, 1},
		{"low score goes directly to navigation", []llm.ChatResult{{Text: "See the **Midterm**.[1]", Usage: usage}}, nil, .01, "See the **Midterm**.[1]", 1, 0},
		{"incomplete response retains sources", []llm.ChatResult{{Text: "Draft.", Usage: usage}}, []error{llm.ErrIncomplete}, .8, "", 1, 1},
		{"empty text at output limit retains sources", []llm.ChatResult{{FinishReason: "length", Usage: usage}}, nil, .8, "", 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Defaults()
			models := &searchModels{
				outcomes: tt.outcomes, chatErrors: tt.errors,
				model: llm.Model{RerankFloorCalibrated: true}, ranks: []llm.Rank{{Index: 0, Score: tt.score}},
			}
			s := Service{cfg: &cfg, models: models, intent: fixedIntent(intent.TriggerAI)}
			reporter := &recordingReporter{}
			fields, err := s.Global(t.Context(), request, reporter)
			if err != nil {
				t.Fatal(err)
			}
			if api.Value(fields["answer"].(*string)) != tt.wantText || len(fields["entitySources"].([]entitySource)) != tt.wantEntities ||
				len(fields["tokens"].([]llm.Usage)) != len(tt.outcomes) || reporter.resets != tt.wantReset {
				t.Fatalf("result = %#v; reporter=%#v", fields, reporter)
			}
			if len(models.calls) != len(tt.outcomes) {
				t.Fatalf("answer invoked %d times", len(models.calls))
			}
			for i, call := range models.calls {
				wantNavigation := tt.score < cfg.GlobalSearchRerankFloor || i > 0
				if call.PipelineID != globalBillingPipeline || call.MaxTokens != globalAnswerBudget ||
					(call.Messages[0]["content"] == navigatePrompt) != wantNavigation || (call.OnDelta != nil) != (i == 0) {
					t.Fatalf("incorrect request %d: %#v", i, call)
				}
			}
		})
	}
}

func TestEntityCardAndSemesterDeduplication(t *testing.T) {
	date := time.Date(2026, 9, 2, 9, 0, 0, 0, time.FixedZone("test", 2*60*60))
	candidate := api.EntityCandidateDTO{
		EntityType: "exercise", Title: api.Ptr("Euler's path"), CourseName: api.Ptr("Algorithms"),
		ExerciseType: api.Ptr("QUIZ"), DueDate: &date, MaxPoints: api.Ptr(4.5), QuizDurationSeconds: api.Ptr(600),
		Passage: api.Ptr("Matching paragraph"), Description: api.Ptr("Description"),
	}
	want := "Quiz exercise: \"Euler's path\" in course 'Algorithms'.\n" +
		"Details: due Wednesday, 02 September 2026 at 07:00 UTC; worth 4.5 points; quiz duration 10 minutes.\nMatching paragraph"
	if got := renderEntityCard(candidate); got != want {
		t.Fatalf("rendered card = %q, want %q", got, want)
	}
	olderDate, recentDate := time.Now().Add(-400*24*time.Hour), time.Now().Add(-10*24*time.Hour)
	older := entitySource{EntityType: "exercise", Title: "Quiz (WS 23/24)", Course: &api.CourseInfo{Id: 1, Name: "Algorithms (WS 23/24)"}, referenceDate: &olderDate}
	recent := entitySource{EntityType: "exercise", Title: "Quiz (SS 24)", Course: &api.CourseInfo{Id: 2, Name: "Algorithms (SS 24)"}, referenceDate: &recentDate}
	items := []entitySource{older, recent}
	if got := dedupeSemesterTwins(items, "quiz deadline"); !reflect.DeepEqual(got, []entitySource{recent}) {
		t.Fatalf("date preference = %#v", got)
	}
	if got := dedupeSemesterTwins(items, "quiz deadline WS 23/24"); !reflect.DeepEqual(got, items) {
		t.Fatalf("semester-qualified query lost a course copy: %#v", got)
	}
	if got := dedupeSemesterTwins(append(items, older), "quiz deadline"); len(got) != 3 {
		t.Fatalf("ambiguous twin grouping lost a course copy: %#v", got)
	}
}
