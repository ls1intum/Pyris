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

func invoke(t *testing.T, h http.Handler, method, path, key, body string, want int) []byte {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", key)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s returned %d (want %d): %s", path, w.Code, want, w.Body.String())
	}
	return w.Body.Bytes()
}

type probeIngestion struct {
	Ingestion
	base string
}

func (p *probeIngestion) FAQExists(_ context.Context, base string, course, id int) (bool, error) {
	p.base = base
	return course == 5000000000 && id == 3, nil
}

func (p *probeIngestion) Visibility(_ context.Context, dto api.LectureUnitVisibilityUpdateDTO) (bool, error) {
	if dto.CourseId == 2 {
		return false, vector.ErrRateLimited
	}
	return dto.CourseId == 1, nil
}

type probeTutor struct {
	Tutor
	started, release chan struct{}
	count            atomic.Int32
}

func (p *probeTutor) Chat(ctx context.Context, dto api.ChatPipelineExecutionDTO, event string, cb callback.Reporter) (callback.Fields, error) {
	p.count.Add(1)
	close(p.started)
	select {
	case <-p.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return callback.Fields{"result": event}, nil
}
