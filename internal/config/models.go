package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// RoleModels accepts both a shared model id and an explicit pair of selections.
type RoleModels struct {
	Cloud string `yaml:"cloud"`
	Local string `yaml:"local"`
}

func (m *RoleModels) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
		m.Local, m.Cloud = n.Value, n.Value
		return nil
	}
	type plain RoleModels
	return n.Decode((*plain)(m))
}

func (c *Config) Resolve(pipeline, variant, role string, local bool) (Model, error) {
	if variant == "" {
		variant = "default"
	}
	models, ok := c.LLMConfiguration[pipeline][variant][role]
	if !ok {
		return Model{}, fmt.Errorf("Missing llm_configuration.%s.%s.%s", pipeline, variant, role)
	}
	id, selection := models.Cloud, "cloud"
	if local && c.LocalLLMEnabled {
		id, selection = models.Local, "local"
	}
	if id == "" {
		return Model{}, fmt.Errorf("Missing llm_configuration.%s.%s.%s.%s", pipeline, variant, role, selection)
	}
	model, ok := c.Models[id]
	if !ok {
		return Model{}, fmt.Errorf("llm_configuration.%s.%s.%s.%s references unknown model id %q", pipeline, variant, role, selection, id)
	}
	return model, nil
}

// Artemis indexes shared material without a user selection. A local query
// must use a compatible local embedding or search by keyword. Searches expect
// the default variants to have filled the index, for cloud queries too.
func (c *Config) localKeywordOnly(queryPipeline string, indexes ...string) bool {
	if !c.LocalLLMEnabled {
		return false
	}
	query, err := c.Resolve(queryPipeline, "default", "embedding", true)
	if err != nil {
		return false // Resolution errors are reported by the normal model checks.
	}
	for _, pipeline := range indexes {
		model, err := c.Resolve(pipeline, "default", "embedding", false)
		if err == nil && model.Model != query.Model {
			return true
		}
	}
	return false
}

func (c *Config) LocalFAQKeywordOnly() bool {
	return c.localKeywordOnly("faq_retrieval_pipeline", "faq_ingestion_pipeline")
}

func (c *Config) LocalLectureKeywordOnly() bool {
	return c.localKeywordOnly("lecture_retrieval_pipeline", "lecture_unit_page_ingestion_pipeline",
		"lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}

func (c *Config) LocalGlobalKeywordOnly() bool {
	// Global search uses segment summaries and transcripts, not page vectors.
	return c.localKeywordOnly("global_search_pipeline", "lecture_unit_segment_summary_pipeline", "transcription_ingestion_pipeline")
}

// Model is the wire configuration shared by the model adapters. Costs may
// explicitly be zero. A missing USD rate must never be treated as free.
type Model struct {
	apiKeyProvided                  bool
	ID                              string         `yaml:"id"`
	Type                            string         `yaml:"type"`
	Model                           string         `yaml:"model"`
	BaseURL                         string         `yaml:"base_url"`
	APIKey                          string         `yaml:"api_key"`
	APIVersion                      string         `yaml:"api_version"`
	Endpoint                        string         `yaml:"endpoint"`
	AzureDeployment                 string         `yaml:"azure_deployment"`
	Host                            string         `yaml:"host"`
	Username                        string         `yaml:"username"`
	Password                        string         `yaml:"password"`
	Options                         map[string]any `yaml:"options"`
	Think                           any            `yaml:"think"`
	RetrievalInstruction            string         `yaml:"retrieval_instruction"`
	Instruction                     string         `yaml:"instruction"`
	RerankPath                      string         `yaml:"rerank_path"`
	RerankFloorCalibrated           bool           `yaml:"rerank_floor_calibrated"`
	RequestTimeout                  float64        `yaml:"request_timeout"`
	RequestTimeoutSeconds           float64        `yaml:"request_timeout_seconds"`
	UseResponsesAPI                 bool           `yaml:"use_responses_api"`
	ExtraBody                       map[string]any `yaml:"extra_body"`
	LeadingSystemMessageOnly        bool           `yaml:"leading_system_message_only"`
	SupportsTemperature             bool           `yaml:"supports_temperature"`
	SupportsReasoningEffort         bool           `yaml:"supports_reasoning_effort"`
	ReasoningEffort                 string         `yaml:"reasoning_effort"`
	ReasoningEffortValues           []string       `yaml:"reasoning_effort_values"`
	ReasoningTokenAllowance         int            `yaml:"reasoning_token_allowance"`
	SupportsLogprobs                bool           `yaml:"supports_logprobs"`
	SupportsTopLogprobs             bool           `yaml:"supports_top_logprobs"`
	SupportsToolChoice              bool           `yaml:"supports_tool_choice"`
	SupportsStructuredOutput        bool           `yaml:"supports_structured_output"`
	StrictTools                     bool           `yaml:"strict_tools"`
	ReplayReasoningItems            bool           `yaml:"replay_reasoning_items"`
	ReplayReasoningContent          bool           `yaml:"replay_reasoning_content"`
	MaxInputTokens                  int            `yaml:"max_input_tokens"`
	CompactionThresholdTokens       int            `yaml:"compaction_threshold_tokens"`
	LongContextThresholdTokens      int            `yaml:"long_context_threshold_tokens"`
	LongContextInputCostMultiplier  float64        `yaml:"long_context_input_cost_multiplier"`
	LongContextOutputCostMultiplier float64        `yaml:"long_context_output_cost_multiplier"`
	InputRate                       float64        `yaml:"cost_per_million_input_token"`
	OutputRate                      float64        `yaml:"cost_per_million_output_token"`
	CachedRate                      *float64       `yaml:"cost_per_million_cached_input_token"`
	WriteRate                       *float64       `yaml:"cost_per_million_cache_write_input_token"`
	InputUSD                        *float64       `yaml:"cost_per_million_input_token_usd"`
	OutputUSD                       *float64       `yaml:"cost_per_million_output_token_usd"`
	CachedUSD                       *float64       `yaml:"cost_per_million_cached_input_token_usd"`
	WriteUSD                        *float64       `yaml:"cost_per_million_cache_write_input_token_usd"`
	RequestRate                     *float64       `yaml:"cost_per_1k_requests"`
}

func (m *Model) UnmarshalYAML(n *yaml.Node) error {
	var defaults struct {
		OllamaStrict bool    `yaml:"effective_strict_tools"`
		Key          *string `yaml:"api_key"`
		Type         string  `yaml:"type"`
		Responses    bool    `yaml:"use_responses_api"`
	}
	if err := n.Decode(&defaults); err != nil {
		return err
	}
	*m = Model{apiKeyProvided: defaults.Key != nil, RequestTimeoutSeconds: 300, RequestTimeout: 10, RerankPath: "/rerank", SupportsTemperature: true,
		SupportsToolChoice: defaults.Type != "ollama", SupportsStructuredOutput: true, StrictTools: defaults.Responses,
		ReplayReasoningItems: true, LongContextInputCostMultiplier: 1, LongContextOutputCostMultiplier: 1}
	if defaults.Type == "ollama" {
		m.StrictTools = defaults.OllamaStrict
		m.Options = map[string]any{}
		m.RequestTimeoutSeconds = 60
	}
	if defaults.Type == "passthrough_reranker" {
		m.Model = "passthrough"
	}
	if defaults.Type == "azure_whisper" {
		m.AzureDeployment = "whisper"
	}
	type plain Model
	if err := n.Decode((*plain)(m)); err != nil {
		return err
	}
	if word, ok := m.Think.(string); ok {
		if value, ok := booleanWord(word); ok {
			m.Think = value
		}
	}
	return nil
}

var Efforts = []string{"none", "minimal", "low", "medium", "high", "xhigh"}

func (m Model) validate() error {
	if m.ID == "" || m.Model == "" {
		return errors.New("id and model are required")
	}
	switch m.Type {
	case "ollama":
		if m.Host == "" {
			return errors.New("missing ollama host")
		}
		if effort, ok := m.Think.(string); ok && !slices.Contains([]string{"low", "medium", "high"}, effort) {
			return errors.New("think must be true, false, low, medium or high")
		}
	case "passthrough_reranker":
	case "openai_chat", "openai_embedding", "openai_completion", "openai_whisper", "azure_chat", "azure_completion", "azure_embedding", "azure_whisper", "cohere_azure", "vllm_rerank":
		// Self-hosted gateways can deliberately accept unauthenticated
		// requests. Require an explicit empty string for that case.
		custom := m.Type == "vllm_rerank" || m.BaseURL != "" && strings.HasPrefix(m.Type, "openai_")
		if m.APIKey == "" && !(custom && m.apiKeyProvided) {
			return errors.New("missing api_key")
		}
		if strings.HasPrefix(m.Type, "azure_") && (m.Endpoint == "" || m.APIVersion == "" || m.AzureDeployment == "") {
			return errors.New("missing Azure endpoint, deployment or API version")
		}
		if m.Type == "vllm_rerank" && m.BaseURL == "" || m.Type == "cohere_azure" && m.Endpoint == "" {
			return errors.New("missing rerank endpoint")
		}
		// Cohere requires a rate even when the operator explicitly sets zero.
		if m.Type == "cohere_azure" && m.RequestRate == nil {
			return errors.New("missing cost_per_1k_requests")
		}
		if (m.Type == "cohere_azure" || m.Type == "vllm_rerank") && !validSeconds(m.RequestTimeout) {
			return errors.New("request_timeout must be positive")
		}
	default:
		return errors.New("unknown model type")
	}
	if !validSeconds(m.RequestTimeoutSeconds) {
		return errors.New("request_timeout_seconds must be positive")
	}
	if m.Type != "openai_chat" && m.Type != "azure_chat" {
		return nil // The other types ignore the settings below.
	}
	if m.ReasoningTokenAllowance < 0 {
		return errors.New("reasoning_token_allowance must not be negative")
	}
	if m.SupportsLogprobs && m.UseResponsesAPI || m.SupportsTopLogprobs && !m.SupportsLogprobs {
		return errors.New("invalid logprobs capabilities")
	}
	if !m.SupportsReasoningEffort && (m.ReasoningEffort != "" || m.ReasoningEffortValues != nil) {
		return errors.New("reasoning_effort requires supports_reasoning_effort")
	}
	if m.ReasoningEffortValues != nil && len(m.ReasoningEffortValues) == 0 {
		return errors.New("empty reasoning_effort_values")
	}
	for _, effort := range m.ReasoningEffortValues {
		if !slices.Contains(Efforts, effort) {
			return errors.New("invalid reasoning_effort_values")
		}
	}
	if m.ReasoningEffort != "" && (!slices.Contains(Efforts, m.ReasoningEffort) || m.ReasoningEffortValues != nil && !slices.Contains(m.ReasoningEffortValues, m.ReasoningEffort)) {
		return errors.New("invalid reasoning_effort")
	}
	return nil
}
