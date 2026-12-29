package config

// This file describes one entry of the model file, its defaults and its rules.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Model is one entry of the model file. Which fields matter depends on the
// type. The package internal/llm turns the entry into requests.
//
// The supports fields describe what the provider accepts. Pyris leaves out what
// a model does not support instead of failing the request.
type Model struct {
	// apiKeyProvided is true if the entry contains api_key, even with an empty
	// value. An empty key is allowed for a self-hosted server without
	// authentication, a forgotten key is not.
	apiKeyProvided bool
	// ID is the unique name under which roles refer to the entry.
	ID string `yaml:"id"`
	// Type selects the protocol: openai_chat, azure_chat, ollama,
	// openai_embedding, azure_embedding, openai_whisper, azure_whisper,
	// cohere_azure, vllm_rerank or passthrough_reranker.
	Type string `yaml:"type"`
	// Model is the name that the provider knows.
	Model string `yaml:"model"`
	// BaseURL is the address of an OpenAI-compatible server, including the
	// version segment. Empty means the official OpenAI API. Azure models use
	// Endpoint and Ollama models use Host instead.
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
	// APIVersion, Endpoint and AzureDeployment address a model on Azure. Cohere
	// uses only Endpoint.
	APIVersion      string `yaml:"api_version"`
	Endpoint        string `yaml:"endpoint"`
	AzureDeployment string `yaml:"azure_deployment"`
	// Host, Username and Password address an Ollama server. The login is only
	// used if APIKey is empty.
	Host     string `yaml:"host"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	// Options are passed to Ollama unchanged.
	Options map[string]any `yaml:"options"`
	// Think switches the reasoning of an Ollama model. It is nil (the server
	// decides), a boolean, or one of low, medium and high.
	Think any `yaml:"think"`
	// RetrievalInstruction is put directly in front of a search query before it
	// is embedded. Stored texts are embedded without it. Only models that were
	// trained this way need it, for example Qwen3-Embedding.
	RetrievalInstruction string `yaml:"retrieval_instruction"`
	// Instruction is put in front of the query of a reranker.
	Instruction string `yaml:"instruction"`
	// RerankPath is appended to BaseURL for a vllm_rerank model.
	RerankPath string `yaml:"rerank_path"`
	// RerankFloorCalibrated is true if the scores of this reranker fit
	// [Config.GlobalSearchRerankFloor]. Without it, global search does not drop
	// candidates by score.
	RerankFloorCalibrated bool `yaml:"rerank_floor_calibrated"`
	// RequestTimeout is the time limit of a reranker in seconds. All other
	// models use RequestTimeoutSeconds.
	RequestTimeout float64 `yaml:"request_timeout"`
	// RequestTimeoutSeconds is how long a provider may send nothing. A long
	// answer does not run into it while it still arrives.
	RequestTimeoutSeconds float64 `yaml:"request_timeout_seconds"`
	// UseResponsesAPI selects the Responses API of OpenAI instead of Chat
	// Completions.
	UseResponsesAPI bool `yaml:"use_responses_api"`
	// ExtraBody is copied into every chat request and replaces fields of the
	// same name. Ollama models ignore it, see Options.
	ExtraBody map[string]any `yaml:"extra_body"`
	// LeadingSystemMessageOnly is set for chat templates that accept a system
	// message only at the beginning. Later ones are sent as user messages.
	LeadingSystemMessageOnly bool `yaml:"leading_system_message_only"`
	SupportsTemperature      bool `yaml:"supports_temperature"`
	SupportsReasoningEffort  bool `yaml:"supports_reasoning_effort"`
	// ReasoningEffort is used when a pipeline does not ask for an effort
	// itself.
	ReasoningEffort string `yaml:"reasoning_effort"`
	// ReasoningEffortValues are the efforts that the model accepts. Nil means
	// all of [ReasoningEfforts].
	ReasoningEffortValues []string `yaml:"reasoning_effort_values"`
	// ReasoningTokenAllowance is added to the output limit of a pipeline,
	// because the limit of the provider covers the reasoning too.
	ReasoningTokenAllowance int `yaml:"reasoning_token_allowance"`
	// SupportsLogprobs is true if the model returns the probability of each
	// token. The autonomous tutor derives its confidence from them.
	SupportsLogprobs bool `yaml:"supports_logprobs"`
	// SupportsTopLogprobs is true if the model also returns the probabilities
	// of the alternatives. It requires SupportsLogprobs.
	SupportsTopLogprobs bool `yaml:"supports_top_logprobs"`
	SupportsToolChoice  bool `yaml:"supports_tool_choice"`
	// SupportsStructuredOutput is true if the provider enforces a JSON Schema.
	// Otherwise the schema is put into the prompt.
	SupportsStructuredOutput bool `yaml:"supports_structured_output"`
	// StrictTools marks tool schemas as strict, so that the provider enforces
	// them.
	StrictTools bool `yaml:"strict_tools"`
	// ReplayReasoningItems sends the encrypted reasoning of the Responses API
	// back while tools are used in the same run.
	ReplayReasoningItems bool `yaml:"replay_reasoning_items"`
	// ReplayReasoningContent does the same for the reasoning text of Chat
	// Completions.
	ReplayReasoningContent bool `yaml:"replay_reasoning_content"`
	// MaxInputTokens is the size of the context window. If it is set, the chat
	// sends the whole history and summarizes old messages when needed. Zero
	// means unknown, and the chat sends only the latest messages.
	MaxInputTokens int `yaml:"max_input_tokens"`
	// CompactionThresholdTokens is the size of a prompt above which old
	// messages are summarized. Zero means half of MaxInputTokens.
	CompactionThresholdTokens int `yaml:"compaction_threshold_tokens"`
	// LongContextThresholdTokens is the input size above which the provider
	// bills the whole request with the two multipliers. Zero means that there
	// is no such price step.
	LongContextThresholdTokens      int     `yaml:"long_context_threshold_tokens"`
	LongContextInputCostMultiplier  float64 `yaml:"long_context_input_cost_multiplier"`
	LongContextOutputCostMultiplier float64 `yaml:"long_context_output_cost_multiplier"`
	// InputRate and OutputRate are prices for one million tokens. They are
	// reported to Artemis with every usage record. The file does not say which
	// currency they have, therefore they are never used for a total in USD.
	InputRate  float64 `yaml:"cost_per_million_input_token"`
	OutputRate float64 `yaml:"cost_per_million_output_token"`
	// CachedInputRate and CacheWriteRate are the prices for input that the
	// provider reads from or writes to its prompt cache. Nil means that
	// InputRate applies.
	CachedInputRate *float64 `yaml:"cost_per_million_cached_input_token"`
	CacheWriteRate  *float64 `yaml:"cost_per_million_cache_write_input_token"`
	// InputRateUSD and the three fields after it are prices for one million
	// tokens in USD. The total cost of a call is computed from them. Nil means
	// unknown, which is not the same as free: a call with an unknown price has
	// no total.
	InputRateUSD       *float64 `yaml:"cost_per_million_input_token_usd"`
	OutputRateUSD      *float64 `yaml:"cost_per_million_output_token_usd"`
	CachedInputRateUSD *float64 `yaml:"cost_per_million_cached_input_token_usd"`
	CacheWriteRateUSD  *float64 `yaml:"cost_per_million_cache_write_input_token_usd"`
	// RequestRate is the price of 1000 requests to a reranker. It is required
	// for Cohere, but no calculation uses it.
	RequestRate *float64 `yaml:"cost_per_1k_requests"`
}

// UnmarshalYAML fills in the defaults, which depend on the type, before it
// reads the entry.
func (m *Model) UnmarshalYAML(node *yaml.Node) error {
	var defaults struct {
		OllamaStrict bool    `yaml:"effective_strict_tools"`
		Key          *string `yaml:"api_key"`
		Type         string  `yaml:"type"`
		Responses    bool    `yaml:"use_responses_api"`
	}
	if err := node.Decode(&defaults); err != nil {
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
	if err := node.Decode((*plain)(m)); err != nil {
		return err
	}
	if value, ok := parseBoolean(fmt.Sprint(m.Think)); ok {
		m.Think = value
	}
	return nil
}

// ReasoningEfforts are all known efforts, from the lowest to the highest. The
// order is used to find the nearest effort that a model accepts.
var ReasoningEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh"}

// validate returns the first problem of the entry that would make its requests
// fail.
func (m Model) validate() error {
	if m.ID == "" || m.Model == "" {
		return errors.New("id and model are required")
	}
	switch m.Type {
	case "ollama":
		if m.Host == "" {
			return errors.New("missing ollama host")
		}
		switch m.Think {
		case nil, true, false, "low", "medium", "high":
		default:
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
		if (m.Type == "cohere_azure" || m.Type == "vllm_rerank") && !isPositiveDuration(m.RequestTimeout) {
			return errors.New("request_timeout must be positive")
		}
	default:
		return errors.New("unknown model type")
	}
	if !isPositiveDuration(m.RequestTimeoutSeconds) {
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
		if !slices.Contains(ReasoningEfforts, effort) {
			return errors.New("invalid reasoning_effort_values")
		}
	}
	if m.ReasoningEffort != "" && (!slices.Contains(ReasoningEfforts, m.ReasoningEffort) || m.ReasoningEffortValues != nil && !slices.Contains(m.ReasoningEffortValues, m.ReasoningEffort)) {
		return errors.New("invalid reasoning_effort")
	}
	return nil
}
