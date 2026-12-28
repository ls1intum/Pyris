package llm

// This file reads replies of the Chat Completions API. Servers such as vLLM
// offer the same API with small differences, which are handled here as well.

import (
	"bytes"
	"encoding/json"
	"regexp"
)

// providerMessage is a message in a reply. A streamed reply uses the same form
// for each part of a message. Ollama uses it too.
type providerMessage struct {
	Content string `json:"content"`
	// ReasoningContent is the reasoning of the model under its older name.
	ReasoningContent string `json:"reasoning_content"`
	// ReasoningValue is the name that newer versions of vLLM use. Other servers
	// put an object here, so the type is not fixed.
	ReasoningValue json.RawMessage `json:"reasoning"`
	// Refusal is the text with which the model refuses to answer.
	Refusal string `json:"refusal"`
	// Calls are the tool calls. In a stream, Index says to which call a part
	// belongs.
	Calls []struct {
		Index    int    `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

// reasoning returns the reasoning text under either name.
func (m providerMessage) reasoning() string {
	var text string
	if m.ReasoningContent == "" && json.Unmarshal(m.ReasoningValue, &text) == nil {
		return text
	}
	return m.ReasoningContent
}

// completion is a reply, or one part of a streamed reply. Then Delta is set
// instead of Message.
type completion struct {
	Choices []struct {
		Message  providerMessage `json:"message"`
		Delta    providerMessage `json:"delta"`
		Finish   string          `json:"finish_reason"`
		Logprobs struct {
			Content []Logprob `json:"content"`
		} `json:"logprobs"`
	} `json:"choices"`
	Usage *providerUsage `json:"usage"`
	// Error is set if the provider accepted the request and failed later.
	Error json.RawMessage `json:"error"`
}

// argumentText returns the arguments of a tool call as text. The standard is
// JSON inside a string, but Ollama sends the object directly.
func argumentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(raw)
}

// answer converts a complete reply. A reply without a choice is
// [ErrIncomplete].
func (c completion) answer() (providerAnswer, error) {
	parsed := providerAnswer{usage: c.Usage}
	if len(c.Choices) == 0 {
		return parsed, ErrIncomplete
	}
	choice := c.Choices[0]
	parsed.text, parsed.reasoning = choice.Message.Content, choice.Message.reasoning()
	parsed.finish, parsed.logprobs = choice.Finish, choice.Logprobs.Content
	if choice.Message.Refusal != "" {
		return parsed, ErrContentFiltered
	}
	for _, call := range choice.Message.Calls {
		parsed.calls = append(parsed.calls, ToolCall{call.ID, call.Function.Name, argumentText(call.Function.Arguments)})
	}
	return parsed, nil
}

// controlToken matches tokens such as "<|return|>", which end an answer and are
// not part of it.
var controlToken = regexp.MustCompile(`^<\|[a-zA-Z0-9_]+\|>$`)

// answerLogprobs returns the tokens that belong to text.
//
// Some providers return the tokens of the hidden reasoning as well, in front of
// the answer. The function finds the last place where the tokens spell text.
// The comparison uses bytes, because one character can be split over several
// tokens. If text is not found at a token boundary, all tokens are returned.
func answerLogprobs(tokens []Logprob, text string) []Logprob {
	if text == "" || len(tokens) == 0 {
		return tokens
	}
	var stream []byte
	bounds := map[int]int{0: 0}
	end := len(tokens)
	for end > 0 && controlToken.MatchString(tokens[end-1].Token) {
		end--
	}
	for i, t := range tokens[:end] {
		if len(t.Bytes) > 0 {
			stream = append(stream, t.Bytes...)
		} else {
			stream = append(stream, t.Token...)
		}
		bounds[len(stream)] = i + 1
	}
	for len(stream) >= len(text) {
		start := bytes.LastIndex(stream, []byte(text))
		if start < 0 {
			break
		}
		i, left := bounds[start]
		j, right := bounds[start+len(text)]
		if left && right {
			return tokens[i:j]
		}
		stream = stream[:start+len(text)-1]
	}
	return tokens
}
