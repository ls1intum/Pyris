package llm

import (
	"bytes"
	"encoding/json"
	"regexp"
)

type providerMessage struct {
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
	// Newer vLLM versions use this name. Other gateways put an object here.
	ReasoningValue json.RawMessage `json:"reasoning"`
	Refusal        string          `json:"refusal"`
	Calls          []struct {
		Index    int    `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (m providerMessage) reasoning() string {
	var text string
	if m.ReasoningContent == "" && json.Unmarshal(m.ReasoningValue, &text) == nil {
		return text
	}
	return m.ReasoningContent
}

type completion struct {
	Choices []struct {
		Message  providerMessage `json:"message"`
		Delta    providerMessage `json:"delta"`
		Finish   string          `json:"finish_reason"`
		Logprobs struct {
			Content []Logprob `json:"content"`
		} `json:"logprobs"`
	} `json:"choices"`
	Usage *providerUsage  `json:"usage"`
	Error json.RawMessage `json:"error"`
}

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

var controlToken = regexp.MustCompile(`^<\|[a-zA-Z0-9_]+\|>$`)

// A provider may expose log probabilities for both hidden reasoning and the
// visible answer. Align bytes on token boundaries, including split UTF-8.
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
