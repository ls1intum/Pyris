package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ls1intum/Pyris/internal/config"
)

var role = Role{Pipeline: "test", Name: "chat"}

func provider(t *testing.T, m Model, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	cfg := config.Defaults()
	m.BaseURL = s.URL + "/v1"
	m.Endpoint = s.URL
	m.Host = s.URL
	m.APIKey = "fixture-key" // pragma: allowlist secret
	m.ID = "deployment"
	m.Model = "test-model"
	cfg.Transcription.WhisperModel = m.ID
	cfg.Models[m.ID] = m
	cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{
		role.Pipeline: {"default": {role.Name: {Local: m.ID, Cloud: m.ID}}},
	}
	return New(&cfg, s.Client())
}

func body(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		t.Error(err)
	}
	return data
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
