package agent

// This file contains the loop between the model and its tools.

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

// finalAnswerInstruction is sent after the last round to a model that cannot be
// told to stop calling tools.
const finalAnswerInstruction = "You have used the maximum number of tool calls for this message. Do not call any more tools. Answer the student now with the information you already have."

// Options are the parameters of [Run.RunTools]. The fields after Tools can be
// empty.
type Options struct {
	// Request contains the messages and the settings. Its tools are replaced by
	// Tools.
	Request llm.ChatRequest
	// Model is the model behind the role of Request. The caller has already
	// resolved it for its own decisions.
	Model llm.Model
	Tools []Tool
	// Activity shows the calls to the student.
	Activity *ActivityTracker
	// ObserveToolOutput gets the result of every successful call exactly as the
	// model reads it. The messages about failed calls are not passed on. The
	// chat uses it to find out which sources the model knows.
	ObserveToolOutput func(string)
	// Narrate gets the text that a model writes before it calls a tool. The
	// same text is passed on only once.
	Narrate func(string)
	// Budget limits the results of the tools.
	Budget *OutputBudget
}

// Result is what [Run.RunTools] returns to a pipeline: the last reply of the
// model and the size of the first request.
type Result struct {
	// Final is the last reply. With an error, it is the reply until then.
	Final llm.ChatResult
	// InputTokens is the size of the first request, which contains the whole
	// history. It is 0 if the provider does not report it.
	InputTokens int
}

// RunTools asks the model and runs its tools until it answers.
//
// A tool that fails does not end the loop. The model gets a message instead and
// can try something else. The method returns an error if a request to the model
// fails or if the context ends. The usage is in [Run.Usage] in both cases.
func (r *Run) RunTools(ctx context.Context, options Options) (Result, error) {
	modelRequest := options.Request
	messages := append([]llm.Message(nil), modelRequest.Messages...)
	modelRequest.Tools = ToolSchemas(options.Tools, options.Model.StrictTools)
	toolsByName := make(map[string]Tool, len(options.Tools))
	for _, tool := range options.Tools {
		toolsByName[tool.Name] = tool
	}
	var result Result
	seenNarration := map[string]bool{}
	for step := 0; step < 15; step++ {
		modelRequest.Messages = messages
		response, err := r.Chat(ctx, modelRequest)
		result.Final = response
		if step == 0 && len(response.Usage) != 0 {
			// There is a record for each billed attempt. The last one belongs to
			// the attempt that succeeded.
			result.InputTokens = response.Usage[len(response.Usage)-1].NumInputTokens
		}
		if err != nil || len(response.Calls) == 0 {
			return result, err
		}
		// The streamed text was not the answer. It is sent as a separate
		// message below.
		if modelRequest.OnReset != nil {
			modelRequest.OnReset()
		}
		if narration := strings.TrimSpace(response.Text); options.Narrate != nil && narration != "" && !seenNarration[narration] {
			options.Narrate(narration)
			seenNarration[narration] = true
		}
		// The original message can contain the reasoning of the model. Some
		// providers need it back.
		message := response.Message
		if message == nil {
			message = AssistantToolMessage(response)
		}
		messages = append(messages, message)
		for _, call := range response.Calls {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			message, err := executeTool(ctx, call, toolsByName, options)
			if err != nil {
				return result, err
			}
			messages = append(messages, message)
		}
	}

	modelRequest.Messages = messages
	if len(modelRequest.Tools) != 0 {
		if options.Model.SupportsToolChoice {
			modelRequest.ToolChoice = "none"
		} else {
			modelRequest.Tools = nil
			modelRequest.Messages = append(modelRequest.Messages, llm.TextMessage("system", finalAnswerInstruction))
		}
	}
	var err error
	result.Final, err = r.Chat(ctx, modelRequest)
	return result, err
}

// AssistantToolMessage returns the message of a model that has called tools,
// for a provider that does not return it itself.
func AssistantToolMessage(response llm.ChatResult) llm.Message {
	calls := make([]any, len(response.Calls))
	for i, call := range response.Calls {
		calls[i] = map[string]any{"id": call.ID, "type": "function", "function": map[string]any{
			"name": call.Name, "arguments": call.Arguments,
		}}
	}
	message := llm.TextMessage("assistant", response.Text)
	message["tool_calls"] = calls
	return message
}

// executeTool runs one call and returns the message with its result. Wrong
// arguments and failures are described in the message. An error means that the
// context has ended.
func executeTool(ctx context.Context, call llm.ToolCall, toolsByName map[string]Tool, options Options) (llm.Message, error) {
	message := llm.Message{"role": "tool", "tool_call_id": call.ID, "name": call.Name}
	tool, found := toolsByName[call.Name]
	arguments, err := parseArguments(call.Arguments)
	if err != nil {
		message["content"] = "Error: " + err.Error()
		return message, nil
	}
	if !found {
		message["content"] = fmt.Sprintf("Error: There is no tool named '%s'. Available tools: %s",
			call.Name, strings.Join(slices.Sorted(maps.Keys(toolsByName)), ", "))
		return message, nil
	}
	activity := options.Activity.start("TOOL", call.Name, toolDetail(call.Name, arguments))
	checked, err := tool.checkArguments(arguments)
	if err != nil {
		options.Activity.finish(activity, "FAILED", "")
		message["content"] = "Error: " + err.Error()
		return message, nil
	}

	value, err := tool.Invoke(ctx, checked)
	if err != nil {
		options.Activity.finish(activity, "FAILED", "")
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.WarnContext(ctx, "Tool failed", "tool", call.Name, "error", err)
		// The error can contain a request or a credential.
		message["content"] = "The tool could not complete its request."
		return message, nil
	}
	text, ok := value.(string)
	if !ok {
		text = modeltext.JSON(value)
	}
	text = options.Budget.shorten(text)
	options.Activity.finish(activity, "FINISHED", resultSummary(call.Name, text))
	if options.ObserveToolOutput != nil {
		options.ObserveToolOutput(text)
	}
	message["content"] = text
	return message, nil
}
