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

// OpenAI grants a separate reasoning budget only on some deployments. Each
// model declares the efforts it accepts. Ties choose the lower cost effort.
func acceptedEffort(model Model, requested string) string {
	if !model.SupportsReasoningEffort {
		return ""
	}
	if requested == "" {
		requested = model.ReasoningEffort
	}
	if requested == "" || len(model.ReasoningEffortValues) == 0 || slices.Contains(model.ReasoningEffortValues, requested) {
		return requested
	}
	position := slices.Index(config.ReasoningEfforts, requested)
	best, distance := "", len(config.ReasoningEfforts)+1
	for i, candidate := range config.ReasoningEfforts {
		difference := max(i-position, position-i)
		if difference < distance && slices.Contains(model.ReasoningEffortValues, candidate) {
			best, distance = candidate, difference
		}
	}
	return best
}

func withLeadingSystemMessageOnly(messages []Message) []Message {
	var result []Message
	leading, hasUser := true, false
	for _, message := range messages {
		if message["role"] != "system" {
			leading = false
			hasUser = hasUser || message["role"] == "user"
			result = append(result, message)
			continue
		}
		if !leading {
			content := append(contentParts("[System note]"), contentParts(message["content"])...)
			result = append(result, Message{"role": "user", "content": content})
			hasUser = true
		} else if len(result) > 0 {
			content := append(slices.Clone(contentParts(result[0]["content"])), contentParts(message["content"])...)
			result[0] = Message{"role": "system", "content": content}
		} else {
			result = append(result, message)
		}
	}
	if !hasUser && len(result) > 0 && result[0]["role"] == "system" {
		result[0] = Message{"role": "user", "content": result[0]["content"]}
	}
	return result
}

func chatParameters(model Model, request ChatRequest) (string, map[string]any) {
	messages, format := request.Messages, request.ResponseFormat
	if format["type"] == "json_schema" && !model.SupportsStructuredOutput {
		schema, _ := format["json_schema"].(map[string]any)
		data, _ := json.Marshal(schema["schema"])
		messages = append(slices.Clone(messages), Message{"role": "system", "content": "Return only a JSON object matching this schema: " + string(data)})
		format = map[string]any{"type": "json_object"}
	}
	if model.LeadingSystemMessageOnly && !model.UseResponsesAPI {
		messages = withLeadingSystemMessageOnly(messages)
	}
	if model.Type == "ollama" {
		return "chat", ollamaParameters(model, request, messages, format)
	}
	route := "chat/completions"
	parameters := map[string]any{"model": model.Model}
	if request.Temperature != nil && model.SupportsTemperature {
		parameters["temperature"] = *request.Temperature
	}
	if len(request.Tools) > 0 && (request.ToolChoice != "none" || model.SupportsToolChoice) {
		parameters["tools"] = request.Tools
		if request.ToolChoice != "" && model.SupportsToolChoice {
			parameters["tool_choice"] = request.ToolChoice
		}
	}
	if request.OnDelta != nil {
		parameters["stream"] = true
	}
	reasoning := acceptedEffort(model, request.ReasoningEffort)
	if model.UseResponsesAPI {
		route = "responses"
		if model.Type == "azure_chat" {
			parameters["model"] = model.AzureDeployment
		}
		parameters["input"] = responsesInput(messages, model.ReplayReasoningItems)
		parameters["store"] = false
		if model.ReplayReasoningItems {
			parameters["include"] = []string{"reasoning.encrypted_content"}
		}
		if reasoning != "" {
			parameters["reasoning"] = map[string]string{"effort": reasoning}
		}
		if request.MaxTokens > 0 {
			parameters["max_output_tokens"] = request.MaxTokens + model.ReasoningTokenAllowance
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
			parameters["text"] = map[string]any{"format": format}
		}
		if parameters["tools"] != nil {
			tools := make([]map[string]any, 0, len(request.Tools))
			for _, tool := range request.Tools {
				if function, ok := tool["function"].(map[string]any); ok {
					definition := maps.Clone(function)
					definition["type"] = "function"
					tools = append(tools, definition)
				} else {
					tools = append(tools, tool)
				}
			}
			parameters["tools"] = tools
		}
	} else {
		parameters["messages"] = messages
		if reasoning != "" {
			parameters["reasoning_effort"] = reasoning
		}
		if request.MaxTokens > 0 {
			parameters["max_completion_tokens"] = request.MaxTokens + model.ReasoningTokenAllowance
		}
		if len(format) > 0 {
			parameters["response_format"] = format
		}
		if request.OnDelta != nil {
			parameters["stream_options"] = map[string]bool{"include_usage": true}
		}
		if request.Logprobs && model.SupportsLogprobs {
			parameters["logprobs"] = true
			if request.TopLogprobs > 0 && model.SupportsTopLogprobs {
				parameters["top_logprobs"] = min(20, request.TopLogprobs)
			}
		}
	}
	maps.Copy(parameters, model.ExtraBody)
	return route, parameters
}
