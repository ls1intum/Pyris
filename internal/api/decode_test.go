package api

import (
	"bytes"
	"strings"
	"testing"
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
