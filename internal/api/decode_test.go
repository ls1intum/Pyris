package api

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestContract(t *testing.T) {
	if _, err := requestSchemas(); err != nil {
		t.Fatal(err)
	}
	dto, err := Decode[ChatPipelineExecutionDTO](strings.NewReader(`{
       "settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test","ArtemisBaseUrl":"https://ignored.test"},
       "chat_mode":"COURSE_CHAT","user":{"id":"9007199254740993"},"course":{"id":21,"extra":2},
       "context":[{"type":"combinedView","video":{"type":"video","lecture_unit_id":"9","timestamp":2.5}}],
       "chat_history":[{"sender":"USER","contents":[{"text_content":"hello"}]}]
    }`))
	if err != nil {
		t.Fatal(err)
	}
	if dto.User.Id != 9007199254740993 || Value(dto.LectureUnitId) != 9 || dto.Settings.ArtemisBaseUrl != "https://example.test" ||
		Value(dto.Settings.Variant) != "default" || Value(dto.User.LangKey) != "en" || len(Value(dto.ChatHistory)) != 1 {
		t.Error("compatibility and default handling failed")
	}
}

func TestValidationOmitsSecrets(t *testing.T) {
	for _, raw := range []string{
		`{"settings":{"authenticationToken":"no-echo","artemisBaseUrl":"url","supportLevel":"no-echo"},"query":"hi"}`,
		`{"settings":{"authenticationToken":"no-echo","artemis_base_url":"url"},"query":"hi"}`,
		`{"settings":null,"query":"no-echo"}`,
		`{"settings":{"authenticationToken":"no-echo","artemisBaseUrl":"url"},"query":" ","limit":11}`,
		`{"settings":{"authenticationToken":"no-echo","artemisBaseUrl":"url"},"query":"Q"}{}`,
		`{"settings": {"authenticationToken":"no-echo"`,
	} {
		_, err := Decode[GlobalSearchRequestDTO](strings.NewReader(raw))
		if err == nil || strings.Contains(err.Error(), "no-echo") {
			t.Errorf("validation failed: %v", err)
		}
	}
}

func TestVisibilityTimestamps(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"1766666666955", "2025-12-25T12:44:26.955Z"},
		{"-1766666666955", "1914-01-07T11:15:33.045Z"},
		{`"1766666666955"`, "2025-12-25T12:44:26.955Z"},
		{"1766666666955.125", "2025-12-25T12:44:26.955125Z"},
		{"-1766666666955.5", "1914-01-07T11:15:33.0445Z"},
		{"1766666666.1234567", "2025-12-25T12:44:26.123457Z"},
		{"20000000000", "2603-10-11T11:33:20Z"},
		{"20000000001", "1970-08-20T11:33:20.001Z"},
		{`"2026-03-08T01:22:23.456123987Z"`, "2026-03-08T01:22:23.456123Z"},
		{`"2025-12-25 10:15+0130"`, "2025-12-25T08:45:00Z"},
		{`"2025-12-25t10:15:36z"`, "2025-12-25T10:15:36Z"},
		{`"2025-12-25_10:15:36,5Z"`, "2025-12-25T10:15:36.5Z"},
		{`"2025-12-25T10:15:36+01"`, ""},
		{`"2025-12-25T10:15:36"`, ""},
	} {
		input := fmt.Sprintf(`{"courseId":1,"lectureId":2,"lectureUnitId":3,"baseUrl":"https://example.test","releaseDate":%s}`, tc.input)
		dto, err := Decode[LectureUnitVisibilityUpdateDTO](strings.NewReader(input))
		if tc.want == "" {
			if err == nil {
				t.Errorf("visibility timestamp without a valid time zone was accepted: %s", tc.input)
			}
			continue
		}
		if err != nil || dto.ReleaseDate == nil || dto.ReleaseDate.UTC().Format(time.RFC3339Nano) != tc.want {
			t.Errorf("%s: got %v, %v, want %s", tc.input, dto.ReleaseDate, err, tc.want)
		}
	}
}

func TestChatHistoryKeepsTokenCountsWhenOptionalCostIsInvalid(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  *float64
	}{
		{"0", Ptr(0.0)}, {"0.04", Ptr(0.04)}, {"null", nil}, {"-1", nil}, {"true", nil},
		{`"0.04"`, nil}, {`{"bad":"shape"}`, nil}, {"1e400", nil},
	} {
		input := fmt.Sprintf(`{
			"settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test"},
			"chatMode":"COURSE_CHAT","user":{"id":7},"course":{"id":42},
			"chatHistory":[{"sender":"LLM","token_usage":{"numInputTokens":12,"totalCostUsd":%s}}]
		}`, tc.input)
		dto, err := Decode[ChatPipelineExecutionDTO](strings.NewReader(input))
		history := Value(dto.ChatHistory)
		if err != nil || len(history) != 1 {
			t.Errorf("%s: lost chat history: %v", tc.input, err)
			continue
		}
		usage := Value(history[0].TokenUsage)
		if Value(usage.NumInputTokens) != 12 || !reflect.DeepEqual(usage.TotalCostUsd, tc.want) {
			t.Errorf("%s: unexpected token usage or cost", tc.input)
		}
	}
}

func TestOptionalClaimUnitIDCannotBeNull(t *testing.T) {
	const input = `{"settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test"},"pyrisLectureUnit":{"courseId":1,"lectureId":2,"lectureUnitId":3},"lectureUnitId":null}`
	if _, err := Decode[IngestionPipelineExecutionDto](strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "body.lectureUnitId") {
		t.Errorf("expected an invalid claim ID, got %v", err)
	}
}

func BenchmarkChatRequest(b *testing.B) {
	const input = `{"settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test"},"chatMode":"COURSE_CHAT","user":{"id":7},"course":{"id":42},"chatHistory":[{"sender":"USER","contents":[{"textContent":"How does recursion stop?"}]}]}`
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Decode[ChatPipelineExecutionDTO](strings.NewReader(input)); err != nil {
			b.Fatal(err)
		}
	}
}

// A claimed job includes the base64-encoded slides. Keep the payload large
// enough to make extra copies visible in both CPU and allocation profiles.
func BenchmarkLectureClaim(b *testing.B) {
	data := []byte(`{"settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test"},"pyrisLectureUnit":{"courseId":1,"lectureId":2,"lectureUnitId":3,"pdfFile":"` + strings.Repeat("AAAA", 1<<20) + `"}}`)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Decode[IngestionPipelineExecutionDto](bytes.NewBuffer(data)); err != nil {
			b.Fatal(err)
		}
	}
}

func TestClaimBindsValidatedAttachmentAndAliases(t *testing.T) {
	for _, name := range []string{"pdfFile", "pdf_file_base64"} {
		input := `{"settings":{"authenticationToken":"test","artemisBaseUrl":"https://example.test"},"pyrisLectureUnit":{"courseId":1,"lectureId":2,"lectureUnitId":3,"` + name + `":"dGVzdA=="}}`
		value, err := Decode[IngestionPipelineExecutionDto](bytes.NewBufferString(input))
		if err != nil || Value(value.PyrisLectureUnit.PdfFile) != "dGVzdA==" || value.PyrisLectureUnit.CourseId != 1 {
			t.Fatalf("valid claim lost its attachment or metadata (%s): %v", name, err)
		}
		bad := strings.Replace(input, `"dGVzdA=="`, `42`, 1)
		if _, err := Decode[IngestionPipelineExecutionDto](bytes.NewBufferString(bad)); err == nil || !strings.Contains(err.Error(), "body.pyrisLectureUnit.pdfFile") {
			t.Fatalf("invalid attachment passed validation: %v", err)
		}
	}
}
