// Package llm adapts Pyris model roles to the configured provider protocols.
package llm

import (
	"net/http"

	"github.com/ls1intum/Pyris/internal/config"
)

type Model = config.Model

type Role struct {
	Pipeline, Variant, Name string
	Local                   bool
}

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

type ToolCall struct{ ID, Name, Arguments string }
type Logprob struct {
	Bytes       []byte    `json:"bytes,omitempty"`
	Token       string    `json:"token"`
	Logprob     float64   `json:"logprob"`
	TopLogprobs []Logprob `json:"top_logprobs,omitempty"`
}

type Rank struct {
	Index int
	Score float64
}

type Segment struct {
	Start        float64 `json:"start"`
	End          float64 `json:"end"`
	NoSpeechProb float64 `json:"no_speech_prob"`
	Text         string  `json:"text"`
}
type Transcript struct {
	Language string    `json:"language"`
	Text     string    `json:"text"`
	Segments []Segment `json:"segments"`
}

type Client struct {
	cfg  *config.Config
	http *http.Client
}

func New(cfg *config.Config, httpClient *http.Client) *Client {
	return &Client{cfg: cfg, http: httpClient}
}

func (c *Client) Resolve(role Role) (Model, error) {
	return c.cfg.Resolve(role.Pipeline, role.Variant, role.Name, role.Local)
}
