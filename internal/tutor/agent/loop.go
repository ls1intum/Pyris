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
	req := options.Request
	conversation := append([]llm.Message(nil), req.Messages...)
	req.Tools = ToolSchemas(options.Tools, options.Model.StrictTools)
	known := make(map[string]Tool, len(options.Tools))
	for _, t := range options.Tools {
		known[t.Name] = t
	}
	var out Result
	seenNarration := map[string]bool{}
	for step := 0; step < 15; step++ {
		req.Messages = conversation
		response, err := r.Chat(ctx, req)
		out.Final = response
		if step == 0 && len(response.Usage) != 0 {
			// A billed retry may accompany the successful attempt.
			out.InputTokens = response.Usage[len(response.Usage)-1].NumInputTokens
		}
		if err != nil || len(response.Calls) == 0 {
			return out, err
		}
		if req.OnReset != nil {
			req.OnReset()
		}
		if narration := strings.TrimSpace(response.Text); options.Narrate != nil && narration != "" && !seenNarration[narration] {
			options.Narrate(narration)
			seenNarration[narration] = true
		}
		message := response.Message
		if message == nil {
			message = AssistantToolMessage(response)
		}
		conversation = append(conversation, message)
		for _, call := range response.Calls {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			message, err := executeTool(ctx, call, known, options)
			if err != nil {
				return out, err
			}
			conversation = append(conversation, message)
		}
	}

	req.Messages = conversation
	if len(req.Tools) != 0 {
		if options.Model.SupportsToolChoice {
			req.ToolChoice = "none"
		} else {
			req.Tools = nil
			req.Messages = append(req.Messages, llm.TextMessage("system", finalAnswerInstruction))
		}
	}
	var err error
	out.Final, err = r.Chat(ctx, req)
	return out, err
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

func executeTool(ctx context.Context, call llm.ToolCall, known map[string]Tool, options Options) (llm.Message, error) {
	message := llm.Message{"role": "tool", "tool_call_id": call.ID, "name": call.Name}
	t, found := known[call.Name]
	args, err := parseArguments(call.Arguments)
	if err != nil {
		message["content"] = "Error: " + err.Error()
		return message, nil
	}
	if !found {
		message["content"] = fmt.Sprintf("Error: There is no tool named '%s'. Available tools: %s",
			call.Name, strings.Join(slices.Sorted(maps.Keys(known)), ", "))
		return message, nil
	}
	handle := options.Activity.start("TOOL", call.Name, toolDetail(call.Name, args))
	bound, err := t.bind(args)
	if err != nil {
		options.Activity.finish(handle, "FAILED", "")
		message["content"] = "Error: " + err.Error()
		return message, nil
	}

	value, err := t.Invoke(ctx, bound)
	if err != nil {
		options.Activity.finish(handle, "FAILED", "")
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
	text = options.Budget.cap(text)
	options.Activity.finish(handle, "FINISHED", toolResult(call.Name, text))
	if options.ObserveToolOutput != nil {
		options.ObserveToolOutput(text)
	}
	message["content"] = text
	return message, nil
}
