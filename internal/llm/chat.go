package llm

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/telemetry"
)

func (c *Client) Chat(ctx context.Context, request ChatRequest) (ChatResult, error) {
	model, err := c.Resolve(request.Role)
	if err != nil {
		return ChatResult{}, err
	}
	switch model.Type {
	case "openai_chat", "azure_chat", "ollama":
	default:
		return ChatResult{}, errors.New("configured role is not a chat model")
	}
	route, parameters := chatParameters(model, request)
	outgoing, err := jsonRequest(model, route, parameters)
	if err != nil {
		return ChatResult{}, err
	}
	outgoing.onRetry = request.OnReset
	start := time.Now()
	var result ChatResult
	var usage []Usage
	err = c.send(ctx, model, outgoing, func(res *http.Response) error {
		// A provider can ignore stream=true and return the entire response.
		streamed := request.OnDelta != nil && !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json")
		var response providerAnswer
		var err error
		switch {
		case model.Type == "ollama":
			response, err = readOllama(res.Body, request, streamed)
		case streamed:
			response, err = readStream(res.Body, request, model.UseResponsesAPI)
		case model.UseResponsesAPI:
			var output responseOutput
			if err = json.NewDecoder(res.Body).Decode(&output); err == nil {
				response, err = output.answer("")
			}
		default:
			var completion completion
			if err = json.NewDecoder(res.Body).Decode(&completion); err == nil {
				response, err = completion.answer()
			}
		}
		if response.usage != nil || err == nil {
			var counters providerUsage
			if response.usage != nil {
				counters = *response.usage
			}
			usage = append(usage, counters.usage(model, request.PipelineID))
		}
		if err != nil {
			return err
		}
		result, err = response.result(model)
		return err
	})
	if err == nil && request.Logprobs && model.SupportsLogprobs && len(result.Logprobs) == 0 {
		slog.WarnContext(ctx, "Model returned no log probabilities, so its answers count as unsure", "model", model.ID)
	}
	result.Usage = usage
	var input, output int
	for _, record := range usage {
		input += record.NumInputTokens
		output += record.NumOutputTokens
	}
	telemetry.RecordCall(ctx, request.Role.Pipeline+"."+request.Role.Name, model.Model, start, input, output, err)
	return result, err
}

type providerAnswer struct {
	text      string
	reasoning string
	calls     []ToolCall
	finish    string
	logprobs  []Logprob
	usage     *providerUsage
	items     []json.RawMessage
}

func (answer providerAnswer) result(model Model) (ChatResult, error) {
	if answer.finish == "content_filter" {
		return ChatResult{}, ErrContentFiltered
	}
	if answer.finish == "length" && len(answer.calls) > 0 {
		return ChatResult{}, ErrIncomplete
	}
	message := Message{"role": "assistant", "content": answer.text}
	if len(answer.calls) > 0 {
		calls := make([]map[string]any, 0, len(answer.calls))
		for _, tool := range answer.calls {
			if tool.Name == "" || tool.ID == "" {
				return ChatResult{}, ErrIncomplete
			}
			function := map[string]any{"name": tool.Name, "arguments": tool.Arguments}
			calls = append(calls, map[string]any{"id": tool.ID, "type": "function", "function": function})
		}
		message["tool_calls"] = calls
		if model.ReplayReasoningContent && answer.reasoning != "" {
			message["reasoning_content"] = answer.reasoning
		}
		if model.ReplayReasoningItems && len(answer.items) > 0 {
			message["provider_items"] = answer.items
		}
	}
	return ChatResult{Message: message, Calls: answer.calls, Text: answer.text, FinishReason: answer.finish, Logprobs: answerLogprobs(answer.logprobs, answer.text)}, nil
}
