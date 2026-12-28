package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ls1intum/Pyris/internal/config"
)

var testRole = Role{Pipeline: "test", Name: "chat"}

func newTestClient(t *testing.T, model Model, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	cfg := config.Defaults()
	model.BaseURL = server.URL + "/v1"
	model.Endpoint = server.URL
	model.Host = server.URL
	model.APIKey = "fixture-key" // pragma: allowlist secret
	model.ID = "deployment"
	model.Model = "test-model"
	cfg.Transcription.WhisperModel = model.ID
	cfg.Models[model.ID] = model
	cfg.LLMConfiguration = map[string]map[string]map[string]config.RoleModels{
		testRole.Pipeline: {"default": {testRole.Name: {Local: model.ID, Cloud: model.ID}}},
	}
	return New(&cfg, server.Client())
}

func requestBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		t.Error(err)
	}
	return data
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
