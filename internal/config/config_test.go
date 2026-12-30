package config

// This file tests loading, compatibility with files of the Python service,
// error texts and the checks of the features.

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
)

// loadTest writes the two files into a temporary directory and loads them.
func loadTest(t *testing.T, application, models string) (*Config, error) {
	t.Helper()
	for name, value := range map[string]string{"APPLICATION_YML_PATH": application, "LLM_CONFIG_PATH": models} {
		file := filepath.Join(t.TempDir(), name+".yml")
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, file)
	}
	return Load()
}

// minimal is the smallest application file that is valid. The first key is
// limited to one installation, the second is not.
const minimal = `
api_keys:
  - token: test
    allowed_base_urls: ["https://Artemis.example:443/a/"]
  - token: all
env_vars: {}
weaviate: {host: localhost, port: 8001, grpc_port: 50051}
`

// TestLoad covers the ordinary path: defaults, both selections of a role,
// defaults that depend on the provider, keys and the health status without a
// chat model.
func TestLoad(t *testing.T) {
	cfg, err := loadTest(t, minimal+`
llm_configuration:
  conversation:
    default: {chat: {local: local, cloud: cloud}, embedding: shared}
`, `
- {id: local, model: test1, type: ollama, host: "http://localhost:9001"}
- {id: cloud, model: test2, type: openai_chat, use_responses_api: true, api_key: fixture}
- {id: shared, model: test3, type: openai_embedding, api_key: fixture}
`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIDocsEnabled || !cfg.LocalLLMEnabled || cfg.IngestionWorker.Capacity != 2 || cfg.LectureIngestion.VisionConcurrency != 4 {
		t.Error("wrong defaults")
	}
	for _, tc := range []struct {
		name  string
		local bool
		want  string
	}{{"chat", true, "local"}, {"chat", false, "cloud"}, {"embedding", false, "shared"}, {"embedding", true, "shared"}} {
		model, err := cfg.ResolveModel("conversation", "", tc.name, tc.local)
		if err != nil || model.ID != tc.want {
			t.Errorf("resolve %v: got %q %v", tc, model.ID, err)
		}
	}
	if cfg.Models["local"].SupportsToolChoice || !cfg.Models["cloud"].StrictTools || !cfg.Models["cloud"].ReplayReasoningItems {
		t.Fatal("incorrect provider defaults")
	}
	if cfg.Authenticate("invalid") != nil || !cfg.Authenticate("test").Permits("https://artemis.example/a") || cfg.Authenticate("test").Permits("https://other.example/a") || !cfg.Authenticate("all").Permits("https://other.example") {
		t.Fatal("key scopes changed")
	}
	if cfg.Weaviate.URL() != "http://localhost:8001/v1" {
		t.Fatal("bad vector URL")
	}
	if cfg.CheckFeatures().Health.Status != "DOWN" {
		t.Fatal("no usable chat pipeline")
	}
}

// usesTest assigns the model "test" to a role, so that a problem in its entry
// stops the start.
const usesTest = "llm_configuration: {conversation: {default: {chat: test}}}\n"

// TestAcceptsFormerConfiguration protects operators during the upgrade: a file
// that started the Python service must start this one, with the same values.
func TestAcceptsFormerConfiguration(t *testing.T) {
	cfg, err := loadTest(t, `
api_keys: [{token: test, allowed_base_urls: ["https://first.example"]}, {token: test}]
env_vars: {}
weaviate: {host: localhost, port: " 8001 ", grpc_port: "50051", http_secure: "yes", grpc_secure: 1}
watchdog_enabled: No
local_llm_enabled: 0
ingestion_worker: {capacity: 3.0}
global_search_rerank_floor: "0.2"
global_search_expand_units: true
global_search_expand_units: "false"
unknown_setting: {enabled: "?"}
lecture_ingestion: {census_confirm_concurrency: 1}
`+usesTest, `
- {id: test, type: openai_chat, model: first, api_key: fixture, supports_temperature: "false", max_input_tokens: "4096",
   cost_per_million_input_token: "0.4", model: last, extra_body: {chat_template_kwargs: {enable_thinking: no, mode: "no", level: On}, stop: [off, x]}}
- {id: test, type: openai_embedding, model: second, api_key: fixture}
- {id: ollama, type: ollama, model: test, host: "http://localhost", reasoning_effort: low, think: "false", supports_tool_choice: "1"}
- {id: embedding, type: openai_embedding, model: test, api_key: fixture, reasoning_effort: low}
- {id: unfinished, type: azure_chat, model: test, api_key: fixture, endpoint: "", api_version: "", azure_deployment: ""}
`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Weaviate.Port != 8001 || cfg.Weaviate.GRPCPort != 50051 || !cfg.Weaviate.HTTPSecure || !cfg.Weaviate.GRPCSecure || cfg.WatchdogEnabled ||
		cfg.LocalLLMEnabled || cfg.IngestionWorker.Capacity != 3 || cfg.Models["ollama"].Think != false || !cfg.Models["ollama"].SupportsToolChoice ||
		cfg.GlobalSearchRerankFloor != .2 || cfg.GlobalSearchExpandUnits {
		t.Errorf("quoted or repeated settings: %+v", cfg)
	}
	if cfg.Authenticate("test").Permits("https://second.example") {
		t.Error("the first of two equal keys must keep its limits")
	}
	model := cfg.Models["test"]
	if model.Model != "last" || model.SupportsTemperature || model.MaxInputTokens != 4096 || model.InputRate != .4 {
		t.Errorf("quoted model settings: %+v", model)
	}
	want := map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": false, "mode": "no", "level": true}, "stop": []any{false, "x"}}
	if !reflect.DeepEqual(model.ExtraBody, want) {
		t.Errorf("extra_body: %v", model.ExtraBody)
	}
	if _, found := cfg.Models["unfinished"]; found || len(cfg.Models) != 3 {
		t.Errorf("models: %v", slices.Collect(maps.Keys(cfg.Models)))
	}
}

// TestMergedConfiguration protects anchors, aliases and merge keys, including
// which of several equal keys wins. A mistake here could give a key to the
// wrong installation.
func TestMergedConfiguration(t *testing.T) {
	cfg, err := loadTest(t, minimal+`
shared: &shared {token: shared, allowed_base_urls: ["https://old.example"], allowed_base_urls: ["https://shared.example"]}
other: &other {token: other, allowed_base_urls: ["https://other.example"]}
api_keys: [{<<: *shared, token: own}, {<<: [*other, *shared]}]
number: &number "7"
ingestion_worker: {capacity: *number}
`, `
- &base {id: a, type: ollama, model: test, host: "http://localhost", request_timeout_seconds: "20", extra_body: {x: {y: 1}}}
- {<<: *base, id: b, request_timeout_seconds: "30"}
- {<<: *base, id: c, think: 1}
`)
	if err != nil {
		t.Fatal(err)
	}
	own, other := cfg.Authenticate("own"), cfg.Authenticate("other")
	if own == nil || !own.Permits("https://shared.example") || own.Permits("https://other.example") ||
		other == nil || !other.Permits("https://other.example") || other.Permits("https://shared.example") {
		t.Errorf("merged keys: %+v", cfg.APIKeys)
	}
	if cfg.IngestionWorker.Capacity != 7 {
		t.Errorf("capacity %d", cfg.IngestionWorker.Capacity)
	}
	a, b, c := cfg.Models["a"], cfg.Models["b"], cfg.Models["c"]
	if a.RequestTimeoutSeconds != 20 || b.RequestTimeoutSeconds != 30 || c.RequestTimeoutSeconds != 20 {
		t.Errorf("merged timeouts: %+v", cfg.Models)
	}
	if a.Think != nil || c.Think != true || c.ExtraBody == nil || !reflect.DeepEqual(a.ExtraBody, c.ExtraBody) {
		t.Errorf("merged options: %+v", cfg.Models)
	}
}

// TestConfigurationErrorsNameTheSetting makes sure that an operator can find a
// mistake, and that no value of the file appears in the message.
func TestConfigurationErrorsNameTheSetting(t *testing.T) {
	for _, tc := range []struct{ app, models, want string }{
		{"ingestion_worker:\n  capacity: secret", "[]", "APPLICATION_YML_PATH: line 9: ingestion_worker.capacity must be a whole number"},
		{"ingestion_worker: {capacity: 2.5}", "[]", "ingestion_worker.capacity must be a whole number"},
		{"ingestion_worker: {allowed_upstream_hosts: }", "[]", "ingestion_worker.allowed_upstream_hosts must be a list of values"},
		{"api_keys: [{token: test, allowed_base_urls: }]", "[]", "api_keys[0].allowed_base_urls must be a list of values"},
		{"api_keys: [{token: test, allowed_base_urls: [null]}]", "[]", "api_keys[0].allowed_base_urls must be a list of values"},
		{"x: &scope {allowed_base_urls: [null]}\napi_keys: [{token: test, <<: *scope}]", "[]", "api_keys[0].allowed_base_urls must be a list of values"},
		{"x: &scope {allowed_base_urls: }\napi_keys: [{token: test, <<: [*scope]}]", "[]", "api_keys[0].allowed_base_urls must be a list of values"},
		{"x: &scope [null]\napi_keys: [{token: test, allowed_base_urls: *scope}]", "[]", "api_keys[0].allowed_base_urls must be a list of values"},
		{"x: &loop [*loop]", "[]", "an anchor contains itself"},
		{"x: &loop {<<: *loop}", "[]", "an anchor contains itself"},
		{"x: {<<: secret}", "[]", "<< needs a mapping"},
		{"langfuse: {enabled: secret}", "[]", "langfuse.enabled must be true or false"},
		{"langfuse: secret", "[]", "APPLICATION_YML_PATH: unexpected type at line 8, check fields and indentation"},
		{"", "- id: test\n  request_timeout_seconds: secret", "LLM_CONFIG_PATH: line 2: [0].request_timeout_seconds must be a number"},
		{"", "- id: test\n  api_key: *secret", "LLM_CONFIG_PATH: invalid YAML, check indentation and quotes"},
		{"", "- id: test\n  api_key: secret: secret", "LLM_CONFIG_PATH: invalid YAML at line 2, check indentation and quotes"},
		{usesTest, "- {id: test, type: openai_chat, model: test}", "LLM_CONFIG_PATH entry 0 (test): missing api_key"},
	} {
		_, err := loadTest(t, minimal+tc.app, tc.models)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("got %v, want %s", err, tc.want)
		}
	}
}

// TestInvalidConfig protects the checks at startup. Each example would
// otherwise fail later, during a request.
func TestInvalidConfig(t *testing.T) {
	for _, extra := range []string{
		"ingestion_worker: {capacity: 0}", "ingestion_worker: {poll_interval_seconds: 0}", "ingestion_worker: {capacity: two}",
		"ingestion_worker: {heartbeat_timeout_seconds: 31}", "ingestion_worker: {heartbeat_interval_seconds: -1}",
		"lecture_ingestion: {language_detection_max_chars: 50}", "lecture_ingestion: {vision_concurrency: 0}",
		"langfuse: {enabled: true}", "global_search_lane_depth_max: 0",
		"llm_configuration: {chat_pipeline: {default: {chat: missing}}}",
		"transcription: {enabled: true, chunk_duration_seconds: 0}",
	} {
		if _, err := loadTest(t, minimal+extra, "[]"); err == nil {
			t.Errorf("accepted %s", extra)
		}
	}
	for _, extra := range []string{
		"request_timeout_seconds: 0", "supports_top_logprobs: true", "use_responses_api: true, supports_logprobs: true",
		"reasoning_effort: low", "supports_reasoning_effort: true, reasoning_effort_values: []",
		"supports_reasoning_effort: true, reasoning_effort: low, reasoning_effort_values: [high]",
		"reasoning_token_allowance: -1", "supports_reasoning_effort: true, reasoning_effort_values: [unlimited]",
		"uses_a_broken_value: [",
	} {
		input := "- {type: openai_chat, model: test, id: test, api_key: must-never-appear, " + extra + "}"
		if _, err := loadTest(t, minimal+usesTest, input); err == nil || strings.Contains(err.Error(), "must-never-appear") {
			t.Errorf("validation %s: %v", extra, err)
		}
	}
}

// TestAuthorizationNormalization protects the comparison of addresses. Two
// spellings of one address must be equal, and a crafted address must be
// refused.
func TestAuthorizationNormalization(t *testing.T) {
	valid := map[string]string{
		"HTTP://EXAMPLE.ORG:80/":         "http://example.org",
		"https://[::1]:443/base//":       "https://[::1]/base",
		"https://example.org:8080/a%2Fb": "https://example.org:8080/a%2Fb",
		"http://127.0.0.1:8080":          "http://127.0.0.1:8080",
	}
	for input, want := range valid {
		if got, ok := NormalizeBaseURL(input); !ok || got != want {
			t.Errorf("%q => %q (%t)", input, got, ok)
		}
	}
	for _, input := range []string{"", "localhost", "https://", "ftp://server", "https://user@tenant", "https://foo?", "https://foo#", "https://foo/x?q",
		"https://foo\u00a0", "http://[x]", "https://[::1]]", "http://foo:99999", "http://foo\n", "http://foo\\@other.test", "http://a:b:c"} {
		if _, ok := NormalizeBaseURL(input); ok {
			t.Errorf("accepted %q", input)
		}
	}
}

// TestFeaturesAndLocalGate protects the admission of a request and the health
// status. Local requests must not reach a cloud model, and a missing dependency
// must be visible before a run starts.
func TestFeaturesAndLocalGate(t *testing.T) {
	t.Setenv("APPLICATION_YML_PATH", "../../integration/application.yml")
	t.Setenv("LLM_CONFIG_PATH", "../../integration/models.yml")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.LocalLLMEnabled = false
	registry := cfg.CheckFeatures()
	if registry.Health.Status != "UP" || *registry.Health.MetaData != "9/9 pipelines have valid LLM configurations" {
		t.Fatalf("bad health: %v", registry.Health)
	}
	if variants, ok := registry.Variants(FeatureChat); !ok || len(variants) != 2 || variants[1].Id != "advanced" {
		t.Fatalf("chat variants: %v", variants)
	}
	if _, ok := registry.Variants(FeatureLectureDeletion); ok {
		t.Error("internal-only feature exposed")
	}
	if issue := registry.ValidateRequest(FeatureChat, api.PipelineExecutionSettingsDTO{Selection: api.Ptr("LOCAL_AI")}); issue == nil || issue.Type != "local_llm_disabled" {
		t.Fatal("local requests must never silently use cloud")
	}
	if issue := registry.ValidateRequest(FeatureChat, api.PipelineExecutionSettingsDTO{Variant: api.Ptr("other")}); issue == nil || issue.Type != "variant_not_available" {
		t.Error("unknown variant accepted")
	}
	delete(cfg.LLMConfiguration, "autonomous_tutor_pipeline")
	if cfg.CheckFeatures().Health.Status != "DEGRADED" {
		t.Fatal("non-critical missing pipeline should degrade")
	}
	delete(cfg.LLMConfiguration, "citation_pipeline")
	if cfg.CheckFeatures().Health.Status != "DOWN" {
		t.Fatal("missing chat dependency must affect readiness")
	}
}

// TestExampleConfiguration makes sure that the example files in the repository
// work after the operator has added the API keys.
func TestExampleConfiguration(t *testing.T) {
	app, err := os.ReadFile("../../application.example.yml")
	if err != nil {
		t.Fatal(err)
	}
	models, err := os.ReadFile("../../llm_config.example.yml")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOME", "before")
	// Only the empty provider credentials in this checked-in example
	// need values for the server to resolve every declared feature.
	cfg, err := loadTest(t, string(app), strings.ReplaceAll(string(models), "api_key:\n", "api_key: fixture\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LocalLLMEnabled {
		t.Fatal("example configuration must not advertise local AI with a shared cloud embedding provider")
	}
	if got := cfg.CheckFeatures().Health; got.Status != "UP" || os.Getenv("SOME") != "value" {
		t.Errorf("example did not become ready: %s", api.Value(got.MetaData))
	}
}

// TestSelfHostedModelCanExplicitlyOmitAuthentication protects the difference
// between an empty key and a forgotten one.
func TestSelfHostedModelCanExplicitlyOmitAuthentication(t *testing.T) {
	for _, model := range []string{"vllm_rerank", "openai_chat", "openai_embedding"} {
		entry := "- {id: test, model: test, type: " + model + ", base_url: http://localhost:9001/v1"
		if _, err := loadTest(t, minimal, entry+`, api_key: ""}`); err != nil {
			t.Errorf("%s: %v", model, err)
		}
		if _, err := loadTest(t, minimal+usesTest, entry+"}"); err == nil {
			t.Errorf("accepted missing key for %s", model)
		}
	}
}

// TestProviderSpecificConfiguration protects rules of single providers: Cohere
// needs a price, and Ollama has its own defaults.
func TestProviderSpecificConfiguration(t *testing.T) {
	cohere := "- {id: rank, model: test, type: cohere_azure, endpoint: http://localhost:9001, api_key: fixture"
	if _, err := loadTest(t, minimal+strings.ReplaceAll(usesTest, "chat: test", "chat: rank"), cohere+"}"); err == nil {
		t.Error("Cohere requires an explicit rate")
	}
	cfg, err := loadTest(t, minimal, cohere+", cost_per_1k_requests: 0}\n- {id: chat, model: test, type: ollama, host: http://localhost:9001, effective_strict_tools: true}")
	if err != nil {
		t.Fatal(err)
	}
	chat := cfg.Models["chat"]
	if !chat.StrictTools || chat.RequestTimeoutSeconds != 60 || chat.Options == nil {
		t.Error("Ollama lost the configured tool schema or provider defaults")
	}
}

// TestLocalSearchComparesTheIndexedModels protects the decision between vector
// and keyword search. It depends on the models of the stored data only, and
// each search looks at the collections that it uses.
func TestLocalSearchComparesTheIndexedModels(t *testing.T) {
	cfg := Defaults()
	cfg.Models["one"] = Model{ID: "one", Model: "shared"}
	cfg.Models["campus"] = Model{ID: "campus", Model: "shared"}
	cfg.Models["two"] = Model{ID: "two", Model: "other"}
	cfg.LLMConfiguration = make(map[string]map[string]map[string]RoleModels)
	for _, name := range []string{"lecture_retrieval_pipeline", "global_search_pipeline", "lecture_unit_page_ingestion_pipeline",
		"lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline"} {
		cfg.LLMConfiguration[name] = map[string]map[string]RoleModels{"default": {"embedding": {Cloud: "one", Local: "campus"}}}
	}
	if cfg.LocalGlobalSearchUsesKeywordsOnly() || cfg.LocalLectureSearchUsesKeywordsOnly() {
		t.Fatal("the same embedding model served at the campus endpoint must allow hybrid search")
	}
	pages := cfg.LLMConfiguration["lecture_unit_page_ingestion_pipeline"]
	pages["advanced"] = map[string]RoleModels{"embedding": {Cloud: "two", Local: "campus"}}
	if cfg.LocalLectureSearchUsesKeywordsOnly() {
		t.Fatal("no search mode expects the embedding of another variant")
	}
	pages["default"] = pages["advanced"]
	if cfg.LocalGlobalSearchUsesKeywordsOnly() || !cfg.LocalLectureSearchUsesKeywordsOnly() {
		t.Fatal("a different page embedding affects only lecture chat")
	}
	cfg.LLMConfiguration["lecture_unit_segment_summary_pipeline"]["default"]["embedding"] = RoleModels{Cloud: "two", Local: "campus"}
	if !cfg.LocalGlobalSearchUsesKeywordsOnly() || !cfg.LocalLectureSearchUsesKeywordsOnly() {
		t.Fatal("a different segment embedding affects both search paths")
	}
}
