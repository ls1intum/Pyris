package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
)

const finalAnswerInstruction = "You have used the maximum number of tool calls for this message. Do not call any more tools. Answer the student now with the information you already have."

type toolParameter struct {
	name     string
	kind     string
	optional bool
}

type tool struct {
	name        string
	description string
	parameters  []toolParameter
	invoke      func(context.Context, toolArguments) (any, error)
}

type toolArguments map[string]any

func (a toolArguments) text(name string) string {
	text, _ := a[name].(string)
	return text
}

func (a toolArguments) integer(name string) int {
	number, _ := a[name].(int)
	return number
}

func (a toolArguments) optionalInt(name string) *int {
	if number, ok := a[name].(int); ok {
		return &number
	}
	return nil
}

func (a toolArguments) optionalNumber(name string) *float64 {
	if number, ok := a[name].(float64); ok {
		return &number
	}
	return nil
}

func (t tool) schema(strict bool) map[string]any {
	fields := make([]property, len(t.parameters))
	for i, parameter := range t.parameters {
		var schema any = map[string]any{"type": parameter.kind}
		if parameter.optional {
			schema = map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
		}
		fields[i] = property{parameter.name, schema}
	}
	function := map[string]any{"name": t.name, "description": t.description, "parameters": jsonObject(fields...)}
	if strict {
		function["strict"] = true
	}
	return map[string]any{"type": "function", "function": function}
}

func toolSchemas(tools []tool, strict bool) []map[string]any {
	schemas := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		schemas = append(schemas, t.schema(strict))
	}
	return schemas
}

func parseToolArguments(raw string) (toolArguments, error) {
	args := toolArguments{}
	if raw == "" {
		return args, nil
	}
	decoded := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, errors.New("tool arguments must be a valid JSON object")
	}
	if decoded == nil {
		return nil, errors.New("tool arguments must be a JSON object")
	}
	for name, value := range decoded {
		var argument any
		decoder := json.NewDecoder(strings.NewReader(string(value)))
		decoder.UseNumber()
		if err := decoder.Decode(&argument); err != nil {
			return nil, err
		}
		args[name] = argument
	}
	return args, nil
}

func (t tool) bind(args toolArguments) (toolArguments, error) {
	bound := make(toolArguments, len(t.parameters))
	unknown := make([]string, 0, len(args))
	for name := range args {
		if !slices.ContainsFunc(t.parameters, func(p toolParameter) bool { return p.name == name }) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) != 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown argument(s) for %s: %s", t.name, strings.Join(unknown, ", "))
	}
	for _, parameter := range t.parameters {
		value := args[parameter.name]
		if value == nil {
			if parameter.optional {
				continue
			}
			return nil, fmt.Errorf("missing required argument '%s' for %s", parameter.name, t.name)
		}
		converted, ok := coerceArgument(value, parameter.kind)
		if !ok {
			return nil, fmt.Errorf("invalid value for '%s' of %s: expected %s", parameter.name, t.name, parameter.kind)
		}
		bound[parameter.name] = converted
	}
	return bound, nil
}

func coerceArgument(value any, kind string) (any, bool) {
	switch kind {
	case "string":
		text, ok := value.(string)
		return text, ok
	case "integer":
		switch value := value.(type) {
		case json.Number:
			n, err := value.Int64()
			if err == nil {
				return int(n), true
			}
			decimal, err := value.Float64()
			integer := int(decimal)
			return integer, err == nil && float64(integer) == decimal
		case string:
			n, err := strconv.Atoi(strings.TrimSpace(value))
			return n, err == nil
		case bool:
			if value {
				return 1, true
			}
			return 0, true
		}
	case "number":
		switch value := value.(type) {
		case json.Number:
			n, err := value.Float64()
			return n, err == nil
		case string:
			n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			return n, err == nil
		case bool:
			if value {
				return 1.0, true
			}
			return 0.0, true
		}
	}
	return nil, false
}

func noArgTool(name, description string, fn func() any) tool {
	return tool{
		name: name, description: description,
		invoke: func(context.Context, toolArguments) (any, error) { return fn(), nil },
	}
}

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

type activity struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	State          string `json:"state"`
	Detail         string `json:"detail,omitempty"`
	Result         string `json:"result,omitempty"`
	DurationMillis *int64 `json:"durationMillis,omitempty"`
}

type activityTracker struct {
	reporter callback.Reporter
	items    []activity
	started  []time.Time
	seq      int
	assigned int
}

func (a *activityTracker) start(kind, name, detail string) int {
	if a == nil {
		return -1
	}
	handle := len(a.items)
	a.items = append(a.items, activity{
		ID: "act-" + strconv.Itoa(handle+1), Kind: kind, Name: name, State: "RUNNING", Detail: detail,
	})
	a.started = append(a.started, time.Now())
	a.progress()
	return handle
}

func (a *activityTracker) finish(handle int, state, result string) {
	if a == nil || handle < 0 {
		return
	}
	item := &a.items[handle]
	duration := time.Since(a.started[handle]).Milliseconds()
	item.State, item.Result, item.DurationMillis = state, result, &duration
	a.progress()
}

func (a *activityTracker) progress() {
	a.seq++
	a.reporter.Progress(callback.Fields{"activities": append([]activity{}, a.items...), "activitySeq": a.seq})
}

func (a *activityTracker) dropCommandActivities() []activity {
	items := make([]activity, 0, len(a.items))
	for _, item := range a.items {
		if item.Kind == "TOOL" {
			items = append(items, item)
		}
	}
	return items
}

func (a *activityTracker) nextMessageActivities() []activity {
	items := make([]activity, 0, len(a.items)-a.assigned)
	for _, item := range a.items[a.assigned:] {
		if item.Kind == "TOOL" {
			items = append(items, item)
		}
	}
	a.assigned = len(a.items)
	return items
}

func curatedToolDetail(name string, args toolArguments) string {
	switch name {
	case "lecture_content_retrieval", "faq_content_retrieval":
		for _, field := range []string{"query", "student_query", "input"} {
			if text, ok := args[field].(string); ok {
				return clipRunes(strings.TrimSpace(text), 120)
			}
		}
	}
	return ""
}

func curatedToolResult(name, text string) string {
	var marker, suffix string
	switch name {
	case "lecture_content_retrieval":
		marker, suffix = "Content:\n---", " sections"
	case "faq_content_retrieval":
		marker, suffix = "[FAQ ID:", " FAQs"
	default:
		return ""
	}
	if n := strings.Count(text, marker); n > 0 {
		return strconv.Itoa(n) + suffix
	}
	return ""
}

type toolOutputBudget struct {
	maxResult int
	remaining int
}

func (b *toolOutputBudget) cap(text string) string {
	if b == nil {
		return text
	}
	limit := min(b.maxResult, b.remaining)
	if len(text) <= limit {
		b.remaining -= len(text)
		return text
	}
	if limit <= 0 {
		return "Output omitted: the tool output for this message has reached its size limit."
	}
	b.remaining -= limit
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "\n[Output shortened: it was too long.]"
}

// properties keeps the declared order in the request. A model that has to
// follow a schema writes its answer in that order, so the source of a citation
// label must come before the keyword.
type properties []property

type property struct {
	name   string
	schema any
}

func (p properties) MarshalJSON() ([]byte, error) {
	out := []byte{'{'}
	for i, field := range p {
		if i > 0 {
			out = append(out, ',')
		}
		name, err := json.Marshal(field.name)
		if err != nil {
			return nil, err
		}
		schema, err := json.Marshal(field.schema)
		if err != nil {
			return nil, err
		}
		out = append(append(append(out, name...), ':'), schema...)
	}
	return append(out, '}'), nil
}

// jsonObject requires every property, as strict schemas do.
func jsonObject(fields ...property) map[string]any {
	required := make([]string, len(fields))
	for i, field := range fields {
		required[i] = field.name
	}
	return map[string]any{
		"type": "object", "properties": properties(fields), "required": required, "additionalProperties": false,
	}
}
