package llm

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"

	"github.com/ls1intum/Pyris/internal/config"
)

type providerMessage struct {
	Content   string `json:"content"`
	Reasoning string `json:"reasoning_content"`
	// Newer vLLM versions use this name. Other gateways put an object here.
	NewReasoning json.RawMessage `json:"reasoning"`
	Refusal      string          `json:"refusal"`
	Calls        []struct {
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
	if m.Reasoning == "" && json.Unmarshal(m.NewReasoning, &text) == nil {
		return text
	}
	return m.Reasoning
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
	var v string
	if json.Unmarshal(raw, &v) == nil {
		return v
	}
	return string(raw)
}

func (c completion) answer() (answer, error) {
	a := answer{usage: c.Usage}
	if len(c.Choices) == 0 {
		return a, ErrIncomplete
	}
	choice := c.Choices[0]
	a.text, a.reasoning = choice.Message.Content, choice.Message.reasoning()
	a.finish, a.logprobs = choice.Finish, choice.Logprobs.Content
	if choice.Message.Refusal != "" {
		return a, ErrContentFiltered
	}
	for _, call := range choice.Message.Calls {
		a.calls = append(a.calls, ToolCall{call.ID, call.Function.Name, argumentText(call.Function.Arguments)})
	}
	return a, nil
}

var controlToken = regexp.MustCompile(`^<\|[a-zA-Z0-9_]+\|>$`)

// A provider may expose log probabilities for both hidden reasoning and the
// visible answer. Align bytes on token boundaries, including split UTF-8.
func visibleLogprobs(tokens []Logprob, text string) []Logprob {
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

// OpenAI grants a separate reasoning budget only on some deployments. Each
// model declares the efforts it accepts. Ties choose the lower cost effort.
func effort(m Model, requested string) string {
	if !m.SupportsReasoningEffort {
		return ""
	}
	if requested == "" {
		requested = m.ReasoningEffort
	}
	if requested == "" || len(m.ReasoningEffortValues) == 0 || slices.Contains(m.ReasoningEffortValues, requested) {
		return requested
	}
	position := slices.Index(config.Efforts, requested)
	best, distance := "", len(config.Efforts)+1
	for i, candidate := range config.Efforts {
		delta := max(i-position, position-i)
		if delta < distance && slices.Contains(m.ReasoningEffortValues, candidate) {
			best, distance = candidate, delta
		}
	}
	return best
}

func leadingOnly(messages []Message) []Message {
	var result []Message
	leading, hasUser := true, false
	for _, msg := range messages {
		if msg["role"] != "system" {
			leading = false
			hasUser = hasUser || msg["role"] == "user"
			result = append(result, msg)
			continue
		}
		if !leading {
			content := append(parts("[System note]"), parts(msg["content"])...)
			result = append(result, Message{"role": "user", "content": content})
			hasUser = true
		} else if len(result) > 0 {
			content := append(slices.Clone(parts(result[0]["content"])), parts(msg["content"])...)
			result[0] = Message{"role": "system", "content": content}
		} else {
			result = append(result, msg)
		}
	}
	if !hasUser && len(result) > 0 && result[0]["role"] == "system" {
		result[0] = Message{"role": "user", "content": result[0]["content"]}
	}
	return result
}

func chatParams(m Model, r ChatRequest) (string, map[string]any) {
	messages, format := r.Messages, r.ResponseFormat
	if format["type"] == "json_schema" && !m.SupportsStructuredOutput {
		schema, _ := format["json_schema"].(map[string]any)
		data, _ := json.Marshal(schema["schema"])
		messages = append(slices.Clone(messages), Message{"role": "system", "content": "Return only a JSON object matching this schema: " + string(data)})
		format = map[string]any{"type": "json_object"}
	}
	if m.LeadingSystemMessageOnly && !m.UseResponsesAPI {
		messages = leadingOnly(messages)
	}
	if m.Type == "ollama" {
		return "chat", ollamaParams(m, r, messages, format)
	}
	route := "chat/completions"
	params := map[string]any{"model": m.Model}
	if r.Temperature != nil && m.SupportsTemperature {
		params["temperature"] = *r.Temperature
	}
	if len(r.Tools) > 0 && (r.ToolChoice != "none" || m.SupportsToolChoice) {
		params["tools"] = r.Tools
		if r.ToolChoice != "" && m.SupportsToolChoice {
			params["tool_choice"] = r.ToolChoice
		}
	}
	if r.OnDelta != nil {
		params["stream"] = true
	}
	reasoning := effort(m, r.ReasoningEffort)
	if m.UseResponsesAPI {
		route = "responses"
		if m.Type == "azure_chat" {
			params["model"] = m.AzureDeployment
		}
		params["input"] = responsesInput(messages, m.ReplayReasoningItems)
		params["store"] = false
		if m.ReplayReasoningItems {
			params["include"] = []string{"reasoning.encrypted_content"}
		}
		if reasoning != "" {
			params["reasoning"] = map[string]string{"effort": reasoning}
		}
		if r.MaxTokens > 0 {
			params["max_output_tokens"] = r.MaxTokens + m.ReasoningTokenAllowance
		}
		if len(format) > 0 {
			if format["type"] == "json_schema" {
				schema, _ := format["json_schema"].(map[string]any)
				format = maps.Clone(schema)
				if format == nil {
					format = make(map[string]any)
				}
				format["type"] = "json_schema"
			}
			params["text"] = map[string]any{"format": format}
		}
		if params["tools"] != nil {
			tools := make([]map[string]any, 0, len(r.Tools))
			for _, t := range r.Tools {
				if fn, ok := t["function"].(map[string]any); ok {
					flat := maps.Clone(fn)
					flat["type"] = "function"
					tools = append(tools, flat)
				} else {
					tools = append(tools, t)
				}
			}
			params["tools"] = tools
		}
	} else {
		params["messages"] = messages
		if reasoning != "" {
			params["reasoning_effort"] = reasoning
		}
		if r.MaxTokens > 0 {
			params["max_completion_tokens"] = r.MaxTokens + m.ReasoningTokenAllowance
		}
		if len(format) > 0 {
			params["response_format"] = format
		}
		if r.OnDelta != nil {
			params["stream_options"] = map[string]bool{"include_usage": true}
		}
		if r.Logprobs && m.SupportsLogprobs {
			params["logprobs"] = true
			if r.TopLogprobs > 0 && m.SupportsTopLogprobs {
				params["top_logprobs"] = min(20, r.TopLogprobs)
			}
		}
	}
	maps.Copy(params, m.ExtraBody)
	return route, params
}
