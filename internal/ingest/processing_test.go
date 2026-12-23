package ingest

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

func TestSegmentUUIDPythonCompatibility(t *testing.T) {
	// weaviate.util.generate_uuid5 with the original ordered identity fields.
	cases := map[string]string{
		"https://artemis.example":               "0ba22313-9b58-50d6-92e7-5e534708e5a8",
		"https://artemis.example/L'Institut":    "eb8d33f4-71f2-547b-b5ad-4c7632a83216",
		"https://artemis.example/a'\"b\\\t\n\r": "aa9270d9-ad9a-5b75-bfc7-09e08d90390d",
		"https://ä.example/中文/🧑\u200d🎓\u00a0":   "5cd15e9d-1a6e-5b62-9b49-d39a2a7082a8",
	}
	for baseURL, want := range cases {
		got := segmentUUID(identity{baseURL: baseURL, courseID: 2147483648, lectureID: 7, unitID: 123}, -1)
		if got != want {
			t.Errorf("segment UUID for %q = %s, want %s", baseURL, got, want)
		}
	}
}

func TestRecursiveUnicodeSplits(t *testing.T) {
	// Reference results from LangChain RecursiveCharacterTextSplitter.
	cases := []struct {
		text string
		want []string
	}{
		{"eine Folie über Datenstrukturen\n\nViele Wörter und Sätze.\nÄpfel 🍎? Natürlich.", []string{
			"eine Folie", "über", "Datenstrukt", "rukturen", "Viele", "Wörter und", "und Sätze.", "Äpfel 🍎?", "Natürlich.",
		}},
		{"  Alfa Beta\nΓάμμα Delta\n\n日本語中文🙂🙂 \r\n Fin.", []string{"Alfa Beta", "Γάμμα Delta", "日本語中文🙂🙂", "Fin."}},
		{strings.Repeat("über🔥", 8), []string{"über🔥über🔥üb", "r🔥über🔥über🔥", "ber🔥über🔥übe", "🔥über🔥über🔥ü", "er🔥über🔥"}},
	}
	for _, tc := range cases {
		if got := splitText(tc.text, 12, 4, slideSplitters); !slices.Equal(got, tc.want) {
			t.Errorf("split %q = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestReconcileDisplayNumbers(t *testing.T) {
	for _, tc := range []struct{ raw, want []int }{
		{[]int{-1, -1, 1, 2, 6, 4}, []int{-1, -1, 1, 2, 3, 4}},
		{[]int{-1, -1, -1}, []int{1, 2, 3}},
		{[]int{5, -1, 7, 1, -1, 3}, []int{5, 6, 7, 1, 2, 3}},
		{[]int{1, -1, 2}, []int{1, 2, 2}},
	} {
		if got := reconcileDisplayNumbers(tc.raw); !slices.Equal(tc.want, got) {
			t.Errorf("reconcile %v = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestAssessPages(t *testing.T) {
	score, flags := assessPages(map[int][]string{
		3: {strings.Repeat("@", 85)},
		5: {"", " "},
		2: {strings.Repeat("é", 79)},
		1: {strings.Repeat("Lehrinhalt ", 12)},
	})
	if score != 0.25 || !slices.Equal(flags, []string{"empty pages: [5]", "thin pages: [2]", "garbled pages: [3]"}) {
		t.Fatalf("page quality = %v %v", score, flags)
	}
}

func TestTranscriptTimingFromInterleavedSlides(t *testing.T) {
	input := []api.TranscriptionSegmentDTO{
		{SlideNumber: api.Ptr(4), StartTime: 0, EndTime: 6, Text: strings.Repeat("Ä", 625) + ". "},
		{SlideNumber: api.Ptr(5), StartTime: 7, EndTime: 8, Text: "This is another slide."},
		{SlideNumber: api.Ptr(4), StartTime: 10, EndTime: 12, Text: strings.Repeat("界", 625)},
	}
	groups := transcriptGroups(&api.TranscriptionDTO{Segments: &input})
	svc := &Service{}
	chunks, err := svc.splitTranscript(t.Context(), llm.Role{}, groups[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || chunks[0].StartTime != 0 || chunks[0].EndTime != 6 ||
		chunks[1].StartTime != 10 || chunks[1].EndTime != 12 {
		t.Fatalf("semantic chunk timestamps ignored source slide groups: %v", chunks)
	}
}

func TestTranscriptRequiresAllContentWithinPage(t *testing.T) {
	stamp := "content-1"
	source := []api.TranscriptionSegmentDTO{
		{SlideNumber: api.Ptr(1), StartTime: 0, EndTime: 2, Text: "One part"},
		{SlideNumber: api.Ptr(1), StartTime: 3, EndTime: 4, Text: "Second part"},
	}
	groups := transcriptGroups(&api.TranscriptionDTO{Segments: &source})
	rows := []vector.Hit{
		{Properties: map[string]any{"ingestion_run_id": "run", "page_number": 1, "content_fingerprint": stamp,
			"segment_start_time": 0.0, "segment_end_time": 2.0, "segment_text": "One part"}},
		{Properties: map[string]any{"ingestion_run_id": "run", "page_number": 1, "content_fingerprint": stamp,
			"segment_start_time": 3.0, "segment_end_time": 4.0, "segment_text": "Second part"}},
	}
	if !completeTranscript(rows, groups, &stamp) || completeTranscript(rows[:1], groups, &stamp) {
		t.Fatal("only a complete transcript may be reused")
	}
	rows[0].Properties["ingestion_run_id"] = "different run"
	if completeTranscript(rows, groups, &stamp) {
		t.Fatal("mixed transcript generations cannot be reused")
	}
}

func TestParallelCancelsOutstandingWork(t *testing.T) {
	started := make(chan struct{})
	done := make(chan struct{})
	_, err := parallel(t.Context(), 5, 2, func(ctx context.Context, i int) (bool, error) {
		switch i {
		case 0:
			close(started)
			<-ctx.Done()
			close(done)
			return false, ctx.Err()
		case 1:
			<-started
			return false, fmt.Errorf("provider rejected a request")
		default:
			t.Errorf("started job %d after the failure", i)
			return false, nil
		}
	}, nil)
	if err == nil || err.Error() != "provider rejected a request" {
		t.Errorf("parallel unexpected error: %v", err)
	}
	select {
	case <-done:
	default:
		t.Fatal("the outstanding provider request was not canceled")
	}
}

func TestPythonStringNonprintableCharacters(t *testing.T) {
	if got := pythonString("abc\x1c\x7f\u200b\U000f0000"); got != `'abc\x1c\x7f\u200b\U000f0000'` {
		t.Fatalf("Python type representation: %q", got)
	}
}

func TestErrorsLeaveOutContent(t *testing.T) {
	if _, err := parseSlide(`{"display_page_number":"Secret title","academic_description":"x"}`); err == nil || strings.Contains(err.Error(), "Secret") {
		t.Errorf("slide number: %v", err)
	}
	long := strings.Repeat("x", 990)
	_, err := commandOutput(t.Context(), "sh", "-c", "echo 'https://video.test/a.m3u8?token=secret"+long+"' >&2; exit 1")
	if err == nil || strings.Contains(err.Error(), "xxx") || !strings.Contains(err.Error(), "https://video.test/a.m3u8?...") {
		t.Errorf("command output: %v", err)
	}
}

func TestSlideResponseFallbacks(t *testing.T) {
	for _, tc := range []struct {
		response string
		want     slide
	}{
		{"```json\n{\"display_page_number\":7,\"academic_description\":\"Math\"}\n```", slide{7, "Math"}},
		{`{"academic_description":"Diagram"}`, slide{-1, "Diagram"}},
		{`{"display_page_number":"2","academic_description":"Chart"}`, slide{2, "Chart"}},
	} {
		got, err := parseSlide(tc.response)
		if err != nil || !reflect.DeepEqual(tc.want, got) {
			t.Fatalf("parse slide %q: %#v %v", tc.response, got, err)
		}
	}
	if _, err := parseSlide(`{"display_page_number":1}`); err == nil {
		t.Fatal("accepted vision response without a description")
	}
}
