package llm

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/ls1intum/Pyris/internal/config"
)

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
