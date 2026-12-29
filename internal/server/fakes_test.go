package server

// This file contains the helpers and the replacements for the pipelines.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/vector"
)

// testConfig returns the configuration of the integration tests. Its key
// "fixture" may use all installations, "limited" only some.
func testConfig(t *testing.T) *config.Config {
	t.Helper()
	t.Setenv("APPLICATION_YML_PATH", "../../integration/application.yml")
	t.Setenv("LLM_CONFIG_PATH", "../../integration/models.yml")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// invoke sends a request to the handler, checks the status and returns the
// body.
func invoke(t *testing.T, handler http.Handler, method, path, key, body string, wantStatus int) []byte {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", key)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != wantStatus {
		t.Fatalf("%s returned %d (want %d): %s", path, response.Code, wantStatus, response.Body.String())
	}
	return response.Body.Bytes()
}

// probeIngestion replaces the ingestion. All methods that a test does not need
// panic.
type probeIngestion struct {
	Ingestion
	// receivedBaseURL is the address that the last call got.
	receivedBaseURL string
}

// FAQExists knows a single FAQ.
func (p *probeIngestion) FAQExists(_ context.Context, baseURL string, courseID, faqID int) (bool, error) {
	p.receivedBaseURL = baseURL
	return courseID == 5000000000 && faqID == 3, nil
}

// UpdateVisibility finds the unit in course 1, reports an overloaded database
// for course 2, and finds nothing in all other courses.
func (p *probeIngestion) UpdateVisibility(_ context.Context, update api.LectureUnitVisibilityUpdateDTO) (bool, error) {
	if update.CourseId == 2 {
		return false, vector.ErrRateLimited
	}
	return update.CourseId == 1, nil
}

// probeTutor replaces the chat with one that waits.
type probeTutor struct {
	Tutor
	// started is closed when the chat has begun.
	started chan struct{}
	// release lets the chat finish when the test closes it.
	release chan struct{}
	calls   atomic.Int32
}

// AnswerChat waits for release and returns the event as its result.
func (p *probeTutor) AnswerChat(ctx context.Context, request api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error) {
	p.calls.Add(1)
	close(p.started)
	select {
	case <-p.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return callback.Fields{"result": event}, nil
}
