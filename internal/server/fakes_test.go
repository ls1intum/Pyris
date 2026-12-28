package server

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

type probeIngestion struct {
	Ingestion
	receivedBaseURL string
}

func (p *probeIngestion) FAQExists(_ context.Context, baseURL string, courseID, faqID int) (bool, error) {
	p.receivedBaseURL = baseURL
	return courseID == 5000000000 && faqID == 3, nil
}

func (p *probeIngestion) UpdateVisibility(_ context.Context, update api.LectureUnitVisibilityUpdateDTO) (bool, error) {
	if update.CourseId == 2 {
		return false, vector.ErrRateLimited
	}
	return update.CourseId == 1, nil
}

type probeTutor struct {
	Tutor
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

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
