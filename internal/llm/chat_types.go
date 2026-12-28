package llm

// This file contains the types that callers use for a chat request and its
// result.

// Message is one message in the form of the Chat Completions API, with the keys
// role and content. The other protocols are derived from it.
//
// An answer with tool calls can have two more keys, "reasoning_content" and
// "provider_items". They contain the reasoning of the model and are only useful
// within the same run. Add the message to the next request unchanged.
type Message map[string]any

// ChatRequest describes one call of a chat model. Settings that the model does
// not support are left out of the request.
type ChatRequest struct {
	Role     Role
	Messages []Message
	// Tools are the schemas of the tools that the model may call.
	Tools []map[string]any
	// ToolChoice is empty (the model decides) or "none" (no tool may be
	// called).
	ToolChoice string
	// ResponseFormat asks for JSON. It has the form of the Chat Completions API
	// with a JSON Schema, or it is nil for text.
	ResponseFormat map[string]any
	// Temperature is nil for the default of the provider.
	Temperature *float64
	// MaxTokens limits the output without the reasoning. Zero means no limit.
	// Ollama ignores it.
	MaxTokens int
	// ReasoningEffort is one of [config.ReasoningEfforts], or empty for the
	// effort of the model entry. The nearest effort that the model accepts is
	// sent.
	ReasoningEffort string
	// Logprobs asks for the probability of each token.
	Logprobs bool
	// TopLogprobs is the number of alternatives per token, at most 20.
	TopLogprobs int
	// OnDelta gets each new part of the text. If it is nil, the answer is not
	// streamed. It is called from the goroutine that called Chat.
	OnDelta func(string)
	// OnReset is called when the text passed to OnDelta so far is void: because
	// the request is repeated, or because the model started to call tools and
	// the text was no answer yet. It can be nil.
	OnReset func()
	// PipelineID is the name under which Artemis books the cost, for example
	// "IRIS_CHAT_COMPACTION". It must be one of the values that Artemis knows.
	PipelineID string
}

// ChatResult is a complete and usable answer.
type ChatResult struct {
	// Text is the visible answer. It can be empty if there are tool calls.
	Text string
	// Message is the answer in the form that the next request of the run needs.
	Message Message
	// Calls are the tools that the model wants to use. If there are none, the
	// answer is final.
	Calls []ToolCall
	// Logprobs belong to Text only, without the reasoning. They are empty if
	// the provider did not return any.
	Logprobs []Logprob
	// Usage has one record for each billed attempt.
	Usage []Usage
	// FinishReason is "length" for an answer of the Chat Completions API that
	// was cut off. The other values depend on the provider.
	FinishReason string
}

// ToolCall is one tool that the model wants to run.
type ToolCall struct {
	// ID connects the result of the tool with this call.
	ID   string
	Name string
	// Arguments are a JSON object as text. The model wrote it, so it can be
	// invalid.
	Arguments string
}

// Logprob is one token of the answer with its probability.
type Logprob struct {
	// Bytes are the bytes of the token. They are needed when a character is
	// split over two tokens. Some providers do not send them.
	Bytes []byte `json:"bytes,omitempty"`
	Token string `json:"token"`
	// Logprob is the natural logarithm of the probability, so it is zero or
	// negative.
	Logprob float64 `json:"logprob"`
	// TopLogprobs are the most probable tokens at this position.
	TopLogprobs []Logprob `json:"top_logprobs,omitempty"`
}
