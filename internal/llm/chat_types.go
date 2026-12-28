package llm

// Message uses the Chat Completions message shape. The adapters translate
// multipart messages, tool calls and in-run reasoning for other providers.
type Message map[string]any

type ChatRequest struct {
	Role            Role
	Messages        []Message
	Tools           []map[string]any
	ToolChoice      string
	ResponseFormat  map[string]any
	Temperature     *float64
	MaxTokens       int
	ReasoningEffort string
	Logprobs        bool
	TopLogprobs     int
	OnDelta         func(string)
	OnReset         func()
	PipelineID      string
}

type ChatResult struct {
	Text         string
	Message      Message
	Calls        []ToolCall
	Logprobs     []Logprob
	Usage        []Usage
	FinishReason string
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type Logprob struct {
	Bytes       []byte    `json:"bytes,omitempty"`
	Token       string    `json:"token"`
	Logprob     float64   `json:"logprob"`
	TopLogprobs []Logprob `json:"top_logprobs,omitempty"`
}
