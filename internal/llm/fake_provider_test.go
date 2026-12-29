package llm

// This file contains the provider that the tests of this package talk to.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ls1intum/Pyris/internal/config"
)

// testRole is the only role in the configuration of [newTestClient].
var testRole = Role{Pipeline: "test", Name: "chat"}

// newTestClient returns a client whose only model is served by handler. model
// sets the type and the capabilities, the function fills in the addresses and
// the key.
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

// requestBody decodes the JSON that the client sent.
func requestBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		t.Error(err)
	}
	return data
}

// roundTripper is a function that replaces the network. Tests with virtual time
// need it, because a real connection does not work there.
type roundTripper func(*http.Request) (*http.Response, error)

// RoundTrip calls the function.
func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
