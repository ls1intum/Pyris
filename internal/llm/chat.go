package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/telemetry"
)

func (c *Client) Chat(ctx context.Context, r ChatRequest) (ChatResult, error) {
	m, err := c.Resolve(r.Role)
	if err != nil {
		return ChatResult{}, err
	}
	switch m.Type {
	case "openai_chat", "azure_chat", "ollama":
	default:
		return ChatResult{}, errors.New("configured role is not a chat model")
	}
	route, params := chatParams(m, r)
	req, err := jsonRequest(m, route, params)
	if err != nil {
		return ChatResult{}, err
	}
	req.onRetry = r.OnReset
	start := time.Now()
	var result ChatResult
	var usage []Usage
	err = c.send(ctx, m, req, func(res *http.Response) error {
		// A provider can ignore stream=true and return the entire response.
		streamed := r.OnDelta != nil && !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json")
		var response answer
		var err error
		switch {
		case m.Type == "ollama":
			response, err = readOllama(res.Body, r, streamed)
		case streamed:
			response, err = readStream(res.Body, r, m.UseResponsesAPI)
		case m.UseResponsesAPI:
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
			usage = append(usage, counters.usage(m, r.PipelineID))
		}
		if err != nil {
			return err
		}
		result, err = response.result(m)
		return err
	})
	if err == nil && r.Logprobs && m.SupportsLogprobs && len(result.Logprobs) == 0 {
		slog.WarnContext(ctx, "Model returned no log probabilities, so its answers count as unsure", "model", m.ID)
	}
	result.Usage = usage
	var input, output int
	for _, u := range usage {
		input += u.NumInputTokens
		output += u.NumOutputTokens
	}
	telemetry.Record(ctx, r.Role.Pipeline+"."+r.Role.Name, m.Model, start, input, output, err)
	return result, err
}

type answer struct {
	text      string
	reasoning string
	calls     []ToolCall
	finish    string
	logprobs  []Logprob
	usage     *providerUsage
	items     []json.RawMessage
}

func (a answer) result(m Model) (ChatResult, error) {
	if a.finish == "content_filter" {
		return ChatResult{}, ErrContentFiltered
	}
	if a.finish == "length" && len(a.calls) > 0 {
		return ChatResult{}, ErrIncomplete
	}
	msg := Message{"role": "assistant", "content": a.text}
	if len(a.calls) > 0 {
		calls := make([]map[string]any, 0, len(a.calls))
		for _, tool := range a.calls {
			if tool.Name == "" || tool.ID == "" {
				return ChatResult{}, ErrIncomplete
			}
			fn := map[string]any{"name": tool.Name, "arguments": tool.Arguments}
			calls = append(calls, map[string]any{"id": tool.ID, "type": "function", "function": fn})
		}
		msg["tool_calls"] = calls
		if m.ReplayReasoningContent && a.reasoning != "" {
			msg["reasoning_content"] = a.reasoning
		}
		if m.ReplayReasoningItems && len(a.items) > 0 {
			msg["provider_items"] = a.items
		}
	}
	return ChatResult{Message: msg, Calls: a.calls, Text: a.text, FinishReason: a.finish, Logprobs: visibleLogprobs(a.logprobs, a.text)}, nil
}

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

type responseOutput struct {
	Status     string            `json:"status"`
	Usage      *providerUsage    `json:"usage"`
	Output     []json.RawMessage `json:"output"`
	Incomplete struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Text  string          `json:"output_text"`
	Error json.RawMessage `json:"error"`
}

func (o responseOutput) answer(fallback string) (answer, error) {
	a := answer{usage: o.Usage, finish: o.Status, items: o.Output}
	if o.Incomplete.Reason == "content_filter" {
		return a, ErrContentFiltered
	}
	if o.Status == "failed" || o.Status == "cancelled" {
		return a, failedResponse(o.Error)
	}
	var text strings.Builder
	complete := o.Status == "" || o.Status == "completed"
	for _, raw := range o.Output {
		var item struct {
			Type, Status, Name, Phase string
			ID                        string `json:"call_id"`
			Arguments                 json.RawMessage
			Content                   []struct{ Type, Text string }
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return a, err
		}
		switch item.Type {
		case "function_call":
			if !complete || item.Status != "" && item.Status != "completed" {
				return a, ErrIncomplete
			}
			a.calls = append(a.calls, ToolCall{item.ID, item.Name, argumentText(item.Arguments)})
		case "message":
			// A response that stopped early is usable only if its answer was
			// written to the end. Commentary announces more work.
			if !complete && item.Phase == "commentary" {
				continue
			}
			if !complete && item.Status != "completed" {
				return a, ErrIncomplete
			}
			for _, part := range item.Content {
				if part.Type == "refusal" {
					return a, ErrContentFiltered
				}
				if part.Type == "output_text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	a.text = text.String()
	if !complete && a.text == "" {
		return a, ErrIncomplete
	}
	if a.text == "" {
		a.text = o.Text
	}
	if a.text == "" && len(a.calls) == 0 {
		a.text = fallback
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
