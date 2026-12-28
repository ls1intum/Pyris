package llm

// This file runs a chat request from the role to the result, independent of the
// protocol.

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

// Chat sends one chat request and returns the complete answer.
//
// If [ChatRequest.OnDelta] is set, it gets the text while it arrives. Attempts
// that failed after the provider had counted tokens are billed too, so the
// result contains the usage of every such attempt, also when Chat returns an
// error. The caller must report this usage to Artemis in both cases.
//
// Chat returns [ErrContentFiltered] if the provider refused the content, and
// [ErrIncomplete] if the answer stopped at a point where it cannot be used.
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
		// A provider can ignore the wish for a stream and send the whole answer
		// at once.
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

// providerAnswer is the reply of a provider after its protocol has been
// removed. It is not checked yet, see [providerAnswer.result].
type providerAnswer struct {
	// text is the part that the user may see.
	text string
	// reasoning is the text that the model wrote for itself, if the provider
	// returns it.
	reasoning string
	calls     []ToolCall
	// finish is the reason why the model stopped, in the words of the provider.
	finish   string
	logprobs []Logprob
	// usage is nil if the reply had no token counts.
	usage *providerUsage
	// items are the raw output items of the Responses API. They contain
	// encrypted reasoning.
	items []json.RawMessage
}

// result checks the answer and turns it into a [ChatResult].
//
// A tool call that was cut off must not run. Its arguments could be valid JSON
// and still be wrong. The answer is then [ErrIncomplete]. A text that was cut
// off is returned, and FinishReason says so.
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
