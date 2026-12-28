package agent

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

const finalAnswerInstruction = "You have used the maximum number of tool calls for this message. Do not call any more tools. Answer the student now with the information you already have."

type Options struct {
	Request           llm.ChatRequest
	Model             llm.Model
	Tools             []Tool
	Activity          *ActivityTracker
	ObserveToolOutput func(string)
	Narrate           func(string)
	Budget            *OutputBudget
}

type Result struct {
	Final       llm.ChatResult
	InputTokens int
}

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
			// A billed retry may accompany the successful attempt.
			result.InputTokens = response.Usage[len(response.Usage)-1].NumInputTokens
		}
		if err != nil || len(response.Calls) == 0 {
			return result, err
		}
		if modelRequest.OnReset != nil {
			modelRequest.OnReset()
		}
		if narration := strings.TrimSpace(response.Text); options.Narrate != nil && narration != "" && !seenNarration[narration] {
			options.Narrate(narration)
			seenNarration[narration] = true
		}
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
		// Retrieval/model errors may contain requests or provider credentials.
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
