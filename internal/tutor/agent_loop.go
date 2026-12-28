package tutor

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/llm"
)

const finalAnswerInstruction = "You have used the maximum number of tool calls for this message. Do not call any more tools. Answer the student now with the information you already have."

type agentOptions struct {
	request     llm.ChatRequest
	model       llm.Model
	tools       []tool
	activity    *activityTracker
	observeText func(string)
	narrate     func(string)
	budget      *toolOutputBudget
}

type agentResult struct {
	final       llm.ChatResult
	inputTokens int
}

func (r *run) agent(ctx context.Context, options agentOptions) (agentResult, error) {
	req := options.request
	conversation := append([]llm.Message(nil), req.Messages...)
	req.Tools = toolSchemas(options.tools, options.model.StrictTools)
	known := make(map[string]tool, len(options.tools))
	for _, t := range options.tools {
		known[t.name] = t
	}
	var out agentResult
	seenNarration := map[string]bool{}
	for step := 0; step < 15; step++ {
		req.Messages = conversation
		response, err := r.chat(ctx, req)
		out.final = response
		if step == 0 && len(response.Usage) != 0 {
			// A billed retry may accompany the successful attempt.
			out.inputTokens = response.Usage[len(response.Usage)-1].NumInputTokens
		}
		if err != nil || len(response.Calls) == 0 {
			return out, err
		}
		if req.OnReset != nil {
			req.OnReset()
		}
		if narration := strings.TrimSpace(response.Text); options.narrate != nil && narration != "" && !seenNarration[narration] {
			options.narrate(narration)
			seenNarration[narration] = true
		}
		message := response.Message
		if message == nil {
			message = assistantToolMessage(response)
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
		if options.model.SupportsToolChoice {
			req.ToolChoice = "none"
		} else {
			req.Tools = nil
			req.Messages = append(req.Messages, textMessage("system", finalAnswerInstruction))
		}
	}
	var err error
	out.final, err = r.chat(ctx, req)
	return out, err
}

func assistantToolMessage(response llm.ChatResult) llm.Message {
	calls := make([]any, len(response.Calls))
	for i, call := range response.Calls {
		calls[i] = map[string]any{"id": call.ID, "type": "function", "function": map[string]any{
			"name": call.Name, "arguments": call.Arguments,
		}}
	}
	message := textMessage("assistant", response.Text)
	message["tool_calls"] = calls
	return message
}

func executeTool(ctx context.Context, call llm.ToolCall, known map[string]tool, options agentOptions) (llm.Message, error) {
	message := llm.Message{"role": "tool", "tool_call_id": call.ID, "name": call.Name}
	t, found := known[call.Name]
	args, err := parseToolArguments(call.Arguments)
	if err != nil {
		message["content"] = "Error: " + err.Error()
		return message, nil
	}
	if !found {
		message["content"] = fmt.Sprintf("Error: There is no tool named '%s'. Available tools: %s",
			call.Name, strings.Join(slices.Sorted(maps.Keys(known)), ", "))
		return message, nil
	}
	handle := options.activity.start("TOOL", call.Name, curatedToolDetail(call.Name, args))
	bound, err := t.bind(args)
	if err != nil {
		options.activity.finish(handle, "FAILED", "")
		message["content"] = "Error: " + err.Error()
		return message, nil
	}

	value, err := t.invoke(ctx, bound)
	if err != nil {
		options.activity.finish(handle, "FAILED", "")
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
		text = jsonText(value)
	}
	text = options.budget.cap(text)
	options.activity.finish(handle, "FINISHED", curatedToolResult(call.Name, text))
	if options.observeText != nil {
		options.observeText(text)
	}
	message["content"] = text
	return message, nil
}
